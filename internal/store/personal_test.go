package store

import "testing"

func TestMomentTagsPinnedAndTodoSync(t *testing.T) {
	db := newTestDB(t)
	m := &Moment{
		Content: "今天 #Go 学习\n- [ ] 写测试\n- [x] 读文档",
		Tags:    []string{"手写", "#Go"},
		Pinned:  true,
	}
	if err := db.SaveMoment(m); err != nil {
		t.Fatal(err)
	}
	if !m.Pinned {
		t.Fatal("新瞬间应保留置顶标记")
	}
	got, err := db.MomentByID(m.ID)
	if err != nil || !got.Pinned {
		t.Fatalf("MomentByID pinned=%v err=%v", got, err)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "手写" || got.Tags[1] != "Go" {
		t.Fatalf("标签合并结果 = %v", got.Tags)
	}
	todos := db.Todos()
	if len(todos) != 2 {
		t.Fatalf("应由瞬间任务生成 2 条待办，实际 %d", len(todos))
	}
	doneCount := 0
	for _, td := range todos {
		if td.Done {
			doneCount++
		}
		if td.MomentID != m.ID {
			t.Fatalf("待办应关联瞬间 %d，实际 %d", m.ID, td.MomentID)
		}
	}
	if doneCount != 1 {
		t.Fatalf("应有 1 条已完成，实际 %d", doneCount)
	}

	// 修改正文：任务完成状态更新，移除的任务被删除，保留的任务不变
	m.Content = "今天 #Go 学习\n- [ ] 写测试\n- [x] 新增任务"
	if err := db.SaveMoment(m); err != nil {
		t.Fatal(err)
	}
	todos = db.Todos()
	if len(todos) != 2 {
		t.Fatalf("同步后待办应为 2 条，实际 %d", len(todos))
	}
	byTitle := map[string]Todo{}
	for _, td := range todos {
		byTitle[td.Title] = td
	}
	if _, ok := byTitle["读文档"]; ok {
		t.Fatal("已移除的任务应被删除")
	}
	if !byTitle["新增任务"].Done || byTitle["写测试"].Done {
		t.Fatalf("任务状态同步异常：%+v", byTitle)
	}

	// 置顶排序优先
	other := &Moment{Content: "普通瞬间"}
	if err := db.SaveMoment(other); err != nil {
		t.Fatal(err)
	}
	list, total := db.Moments(1, 10, false)
	if total != 2 || len(list) != 2 || list[0].ID != m.ID {
		t.Fatalf("置顶瞬间应排在最前，total=%d list=%+v", total, list)
	}

	// 删除瞬间级联清理待办
	if err := db.DeleteMoment(m.ID); err != nil {
		t.Fatal(err)
	}
	if len(db.Todos()) != 0 {
		t.Fatal("删除瞬间应清理关联待办")
	}
}

func TestTodoToggleAndDelete(t *testing.T) {
	db := newTestDB(t)
	td := &Todo{Title: "手动待办", Priority: "high", DueDate: "2026-01-01"}
	if err := db.SaveTodo(td); err != nil {
		t.Fatal(err)
	}
	got, err := db.TodoByID(td.ID)
	if err != nil || got.Title != "手动待办" || got.Done {
		t.Fatalf("TodoByID = %+v, %v", got, err)
	}
	toggled, err := db.ToggleTodo(td.ID)
	if err != nil || !toggled.Done || toggled.DoneAt == "" {
		t.Fatalf("ToggleTodo = %+v, %v", toggled, err)
	}
	toggled, err = db.ToggleTodo(td.ID)
	if err != nil || toggled.Done || toggled.DoneAt != "" {
		t.Fatalf("再次 ToggleTodo = %+v, %v", toggled, err)
	}
	if err := db.DeleteTodo(td.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.TodoByID(td.ID); err == nil {
		t.Fatal("删除后不应再查到待办")
	}
}

func TestSubscriptionsSummaryAndDue(t *testing.T) {
	db := newTestDB(t)
	today := "2026-06-01"
	subs := []*Subscription{
		{Name: "iCloud+", Category: "云存储", Amount: 68, Currency: "CNY", Cycle: "monthly", NextDue: "2026-06-03", RemindDays: 3, Enabled: true},
		{Name: "QQ音乐", Amount: 120, Cycle: "yearly", NextDue: "2026-07-01", RemindDays: 5, Enabled: true},
		{Name: "已停用", Amount: 999, Cycle: "monthly", NextDue: "2026-06-02", RemindDays: 3, Enabled: false},
	}
	for _, sub := range subs {
		if err := db.SaveSubscription(sub); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := db.SubscriptionByID(subs[0].ID); err != nil || got.Name != "iCloud+" || !got.Enabled {
		t.Fatalf("SubscriptionByID = %+v, %v", got, err)
	}
	sum := db.SubscriptionSummary(today)
	if sum.Total != 3 || sum.Enabled != 2 {
		t.Fatalf("汇总数量异常：%+v", sum)
	}
	// 月折算：68 + 120/12 = 78；年折算 = 936
	if sum.Monthly < 77.99 || sum.Monthly > 78.01 || sum.Yearly < 935.9 || sum.Yearly > 936.1 {
		t.Fatalf("金额折算异常：%+v", sum)
	}
	if sum.DueSoon != 1 {
		t.Fatalf("即将到期数应为 1，实际 %d", sum.DueSoon)
	}
	due := db.DueSubscriptions(today)
	if len(due) != 1 || due[0].Name != "iCloud+" {
		t.Fatalf("到期提醒结果 = %+v", due)
	}
	// 更新与删除
	subs[0].Amount = 88
	if err := db.SaveSubscription(subs[0]); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.SubscriptionByID(subs[0].ID); got.Amount != 88 {
		t.Fatalf("更新金额失败：%+v", got)
	}
	if err := db.DeleteSubscription(subs[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(db.Subscriptions()) != 2 {
		t.Fatal("删除订阅后数量应为 2")
	}
	// 默认币种与周期
	plain := &Subscription{Name: "默认项", Enabled: true}
	if err := db.SaveSubscription(plain); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.SubscriptionByID(plain.ID); got.Currency != "CNY" || got.Cycle != "monthly" {
		t.Fatalf("默认字段填充异常：%+v", got)
	}
}
