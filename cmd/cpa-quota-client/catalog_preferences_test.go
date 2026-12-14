package main

import (
	"strings"
	"testing"
)

func TestCatalogFavoriteWholeModel(t *testing.T) {
	var p catalogPreferences
	if !p.toggleFavorite("GPT-6.3-Astra") || !p.isFavorite("gpt-6.3-ASTRA") ||
		p.isFavorite("gpt-6.3") || p.isFavorite("gpt-6.3-astra-max") {
		t.Fatal("星标只匹配完整模型标识，不区分大小写")
	}
	if !p.toggleFavorite("组织/Task-fast:v1") || !p.isFavorite("组织/task-fast:V1") {
		t.Fatal("支持含中文、命名空间与标点的模型名")
	}
	if p.toggleFavorite("gpt-6.3-astra") || p.isFavorite("GPT-6.3-astra") || len(p.Favorites) != 1 {
		t.Fatal("再次点击只移除对应模型")
	}
	for _, id := range []string{"", "Standard", " model", "model\n", strings.Repeat("a", 129),
		"https://example.invalid", "org/SK-test", "CUM-test", "Api-Key:sample"} {
		if p.toggleFavorite(id) || p.isFavorite(id) {
			t.Errorf("不允许收藏 %q", id)
		}
	}
}
