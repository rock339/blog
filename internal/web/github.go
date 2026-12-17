package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

type ghRepo struct {
	Name        string   `json:"name"`
	FullName    string   `json:"full_name"`
	Description string   `json:"description"`
	HTMLURL     string   `json:"html_url"`
	Stars       int      `json:"stargazers_count"`
	Language    string   `json:"language"`
	Topics      []string `json:"topics"`
	PushedAt    string   `json:"pushed_at"`
	Fork        bool     `json:"fork"`
	Archived    bool     `json:"archived"`
}

func (s *Server) githubGet(ctx context.Context, path string, accept string) ([]byte, error) {
	cfg := s.DB.Settings()
	url := "https://api.github.com" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "QuvynBlog/1.0")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token := strings.TrimSpace(cfg["github_token"]); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("GitHub API %s: %s", resp.Status, util.Truncate(string(body), 120))
	}
	return body, nil
}

// syncGitHubProjects 同步 GitHub 仓库。
func (s *Server) syncGitHubProjects(parent context.Context, id int64) (string, error) {
	cfg := s.DB.Settings()
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	db := s.DB.WithContext(ctx)
	if id > 0 {
		p, err := db.ProjectByID(id)
		if err != nil {
			return "", fmt.Errorf("项目不存在")
		}
		if p.GitHubRepo == "" {
			return "", fmt.Errorf("该项目没有填写 GitHub 仓库")
		}
		if err := s.syncOneRepo(ctx, p.GitHubRepo, p); err != nil {
			return "", err
		}
		return "已同步 " + p.Name, nil
	}
	username := strings.TrimSpace(cfg["github_username"])
	if username == "" {
		return "", fmt.Errorf("请先在设置中填写 GitHub 用户名")
	}
	body, err := s.githubGet(ctx, "/users/"+username+"/repos?per_page=100&sort=updated", "")
	if err != nil {
		return "", err
	}
	var repos []ghRepo
	if err := json.Unmarshal(body, &repos); err != nil {
		return "", err
	}
	existing := map[string]store.Project{}
	for _, p := range db.Projects() {
		if p.GitHubRepo != "" {
			existing[strings.ToLower(p.GitHubRepo)] = p
		}
	}
	count := 0
	readmeBudget := 8
	for _, repo := range repos {
		if repo.Fork || repo.Archived {
			continue
		}
		p, ok := existing[strings.ToLower(repo.FullName)]
		if !ok {
			p = store.Project{GitHubRepo: repo.FullName}
		}
		applyRepo(&p, repo)
		if err := db.SaveProject(&p); err != nil {
			continue
		}
		if readmeBudget > 0 {
			_ = s.syncReadme(ctx, &p)
			readmeBudget--
		}
		count++
	}
	s.PurgeCache()
	return fmt.Sprintf("已同步 %d 个仓库", count), nil
}

func applyRepo(p *store.Project, repo ghRepo) {
	if !p.CustomName || p.Name == "" {
		p.Name = repo.Name
	}
	if strings.TrimSpace(p.Description) == "" {
		p.Description = repo.Description
	}
	p.URL = repo.HTMLURL
	p.Stars = repo.Stars
	p.Language = repo.Language
	p.Topics = repo.Topics
	p.PushedAt = repo.PushedAt
	p.GitHubRepo = repo.FullName
}

func (s *Server) syncOneRepo(ctx context.Context, repo string, p *store.Project) error {
	body, err := s.githubGet(ctx, "/repos/"+repo, "")
	if err != nil {
		return err
	}
	var r ghRepo
	if err := json.Unmarshal(body, &r); err != nil {
		return err
	}
	applyRepo(p, r)
	if err := s.DB.WithContext(ctx).SaveProject(p); err != nil {
		return err
	}
	return s.syncReadme(ctx, p)
}

func (s *Server) syncReadme(ctx context.Context, p *store.Project) error {
	if p.GitHubRepo == "" {
		return nil
	}
	langBody, err := s.githubGet(ctx, "/repos/"+p.GitHubRepo+"/languages", "")
	if err == nil {
		var langs map[string]int64
		if json.Unmarshal(langBody, &langs) == nil && len(langs) > 0 {
			total := int64(0)
			for _, v := range langs {
				total += v
			}
			shares := []store.LanguageShare{}
			for name, v := range langs {
				if total > 0 {
					shares = append(shares, store.LanguageShare{Name: name, Percent: float64(v) / float64(total) * 100})
				}
			}
			sort.Slice(shares, func(i, j int) bool { return shares[i].Percent > shares[j].Percent })
			p.Languages = shares
		}
	}
	body, err := s.githubGet(ctx, "/repos/"+p.GitHubRepo+"/readme", "application/vnd.github.raw")
	if err != nil {
		return err
	}
	content := string(body)
	content = s.localizeReadmeImages(ctx, p.GitHubRepo, content)
	res := s.renderMarkdown(content)
	p.ReadmeHTML = res.HTML
	p.ReadmeFetchedAt = store.Now()
	return s.DB.WithContext(ctx).SaveProject(p)
}

func (s *Server) localizeReadmeImages(ctx context.Context, repo, content string) string {
	matches := imageLinkRe.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return content
	}
	ownerRepo := strings.SplitN(repo, "/", 2)
	branch := "HEAD"
	dir := filepath.Join(s.UploadDir, "projects", strings.ReplaceAll(repo, "/", "_"))
	_ = os.MkdirAll(dir, 0o750)
	prefix := "/uploads/projects/" + strings.ReplaceAll(repo, "/", "_") + "/"
	replacements := map[string]string{}
	budget := 12
	for _, m := range matches {
		raw := strings.TrimSpace(m[2])
		if strings.HasPrefix(raw, "http") || strings.HasPrefix(raw, "data:") || strings.HasPrefix(raw, "/uploads/") {
			continue
		}
		if budget <= 0 {
			break
		}
		if strings.HasPrefix(raw, "//") {
			raw = "https:" + raw
		}
		var remote string
		if strings.HasPrefix(raw, "/") && len(ownerRepo) == 2 {
			remote = "https://raw.githubusercontent.com/" + repo + "/" + branch + raw
		} else if len(ownerRepo) == 2 {
			remote = "https://raw.githubusercontent.com/" + repo + "/" + branch + "/" + strings.TrimPrefix(raw, "./")
		}
		if remote == "" {
			continue
		}
		name := util.RandomHex(6) + filepath.Ext(raw)
		if err := downloadFile(ctx, remote, filepath.Join(dir, name)); err != nil {
			continue
		}
		replacements[raw] = prefix + name
		budget--
	}
	for old, newURL := range replacements {
		content = strings.ReplaceAll(content, "]("+old+")", "]("+newURL+")")
		content = strings.ReplaceAll(content, `src="`+old+`"`, `src="`+newURL+`"`)
	}
	return content
}

func downloadFile(ctx context.Context, url, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "QuvynBlog/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("download %s", resp.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(f, io.LimitReader(resp.Body, 5<<20))
	return err
}

var imageLinkRe = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
