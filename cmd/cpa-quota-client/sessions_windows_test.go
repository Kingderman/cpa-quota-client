package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func exampleSessions(now time.Time, count int) []codexstats.Session {
	projects := []string{"Quota Studio", "桌面客户端", "模型网关", "Docs", "报表服务", "实验工作区", "同步工具", "研发看板", "移动客户端", "模型网关", "命令行工具"}
	models := []string{"gpt-5.4", "gpt-5.3-codex", "gpt-5.4-mini", "gpt-5.4"}
	items := make([]codexstats.Session, count)
	for i := range items {
		used := int64(117486 + i*80731%260000)
		if used > 272000 {
			used -= 272000
		}
		input := used - 616
		hit := int64(104448)
		if i != 0 {
			hit = input * int64(24+(i*37)%73) / 100
		}
		speed := 72.4 + float64((19*i)%62)
		items[i] = codexstats.Session{
			Project: projects[i%len(projects)], ID: fmt.Sprintf("%08x", 0x10c58d9a+i*0x15f39e),
			StartedAt: now.Add(time.Duration(i-count) * time.Minute),
			UpdatedAt: now.Add(-time.Duration(i) * time.Second),
			Snapshot: codexstats.Snapshot{
				Status: "运行中", TPSHeld: i == 1,
				Model: models[i%len(models)], ContextUsed: used, ContextWindow: 272000, Input: input, Cached: hit, TPS: speed,
				HasContext: true, HasCache: true, HasTPS: true, UsageAt: now.Add(-time.Duration(i+1) * time.Second),
				SpeedAt: now.Add(-time.Duration(i+12) * time.Second),
				History: []float64{51, 54, 61, 58, 62, 64, 57, 52, 56, 68, 76, 67, 69, 65, 71, speed},
			},
		}
		if i%2 == 1 {
			items[i].History = []float64{121, 85, 103, 77, 99, 88, 85, speed}
		}
		if i == 6 {
			items[i].Snapshot = codexstats.Snapshot{Model: items[i].Model}
		}
	}
	return items
}

func TestSessionBoardChanges(t *testing.T) {
	all := exampleSessions(time.Now(), expandedRows+1)
	a := newDesktop(96)
	a.page = overview
	a.setSessions(all[:1], "运行中", nil)
	if !a.shown(idStats) || a.shown(idSessionRow) || !strings.Contains(a.label(idStats), all[0].ID) {
		t.Fatal("单会话应显示详细图表与短标识")
	}
	a.setSessions(all, "运行中", nil)
	if a.shown(idStats) || !a.shown(idSessionRow) || !a.shown(idQuery) {
		t.Fatal("新任务开始后应自动切换为多行视图")
	}
	a.pageBy(1)
	a.openSession(1)
	target := all[sessionRows+1]
	if a.selectedID != target.ID || !a.shown(idSessionBack) {
		t.Fatal("详情选中了错误的会话")
	}
	a.setSessions(all[2:], "运行中", nil)
	if got, ok := a.detail(); !ok || got.ID != target.ID || a.sessionPage != 0 {
		t.Fatal("前面的会话退出后详情被其他任务替换")
	}
	a.backToSessions()
	if !a.listing() || !strings.Contains(a.label(idSessionRow+3), target.ID) {
		t.Fatal("应返回所选会话所在页")
	}
	a.openSession(3)
	restarted := append([]codexstats.Session{}, all[2:]...)
	restarted[3].StartedAt = target.StartedAt.Add(time.Hour)
	a.setSessions(restarted, "运行中", nil)
	if !a.listing() || a.selectedID != "" {
		t.Fatal("同一会话新任务继承了上一轮详情")
	}
	a.setSessions(nil, "暂无运行中的任务", &target)
	if len(a.sessions) != 0 || a.sessionPages() != 0 || !strings.Contains(a.label(idStats), "最近完成") {
		t.Fatal("最近完成任务不能记为运行中")
	}
	a.setSessions(nil, "暂无运行中的任务", nil)
	if _, ok := a.detail(); ok || strings.Contains(a.label(idStats), target.ID) {
		t.Fatal("没有可用会话时保留了旧数据")
	}
}

func TestExpandedBoardKeepsQuota(t *testing.T) {
	all := exampleSessions(time.Now(), expandedRows+1)
	a := newDesktop(96)
	a.page = overview
	a.setSessions(all, "运行中", nil)
	a.reading = resultReading([]quotaclient.Row{{Label: "今日剩余", Value: "75%"}}, nil)
	ctx, id, _ := a.request.begin()
	a.toggleExpanded()
	a.command(1, 0)
	if !a.fullList() || a.shown(idQuota) || a.shown(idQuery) || a.sessionPages() != 2 || !a.shown(idSessionRow+expandedRows-1) {
		t.Fatal("展开模式布局错误")
	}
	a.openSession(7)
	if !a.shown(idQuery) || !a.shown(idQuota) {
		t.Fatal("查看单个会话时应恢复额度")
	}
	a.backToSessions()
	if !a.fullList() {
		t.Fatal("应返回原来的展开视图")
	}
	a.setSessions(all[:sessionRows], "运行中", nil)
	if a.expanded || !a.shown(idQuota) || len(a.reading.rows) != 1 || ctx.Err() != nil || !a.request.finish(id) {
		t.Fatal("会话变化不得影响额度或请求状态")
	}
}

func TestSessionBoardPaginationAndBounds(t *testing.T) {
	all := exampleSessions(time.Now(), 24)
	for n := 2; n <= len(all); n++ {
		for _, expanded := range []bool{false, true} {
			a := newDesktop(96)
			a.page = overview
			a.setSessions(all[:n], "运行中", nil)
			if expanded {
				a.toggleExpanded()
			}
			seen := 0
			for p := 0; p < a.sessionPages(); p++ {
				if p != 0 {
					a.pageBy(1)
				}
				bottom := 143
				for id := idSessionRow; id < idQuota; id++ {
					if !a.shown(id) {
						continue
					}
					r := a.controlBounds(id)
					edge := 267
					if a.fullList() {
						edge = 514
					}
					if r.y != bottom || r.y+r.h > edge || r.h < 31 {
						t.Fatalf("第 %d/%d 页会话布局溢出：%+v", p, n, r)
					}
					bottom += r.h
					if !strings.Contains(a.label(id), all[seen].ID) {
						t.Fatal("会话顺序不稳定")
					}
					seen++
				}
			}
			if seen != n {
				t.Fatalf("%d 个任务只展示了 %d 个", n, seen)
			}
		}
	}
}
