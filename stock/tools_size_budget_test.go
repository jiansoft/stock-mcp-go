package stock

// 本檔案守住 tools/list 的大小:MCP 用戶端每次對話都會把整份工具目錄放進模型上下文,
// 新增工具或加長描述時若超過預算,測試會失敗並列出最大的工具,提醒先精簡再加。

import (
	"cmp"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// toolListBudget 是整份 tools/list 序列化後的位元組上限(2026-12-12 實測 162,576)。
	toolListBudget = 170_000
	// toolBudget 是單一工具的位元組上限(最大的是 compare_screen_backtests,約 19 KB)。
	toolBudget = 20_000
)

func TestToolListSizeBudget(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "0.0.1"}, nil)
	AddTools(server, NewAPIClient("http://127.0.0.1:1", "test-key", time.Second), nil)
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := server.Connect(t.Context(), t1, nil); err != nil {
		t.Fatalf("server.Connect:%v", err)
	}
	cs, err := client.Connect(t.Context(), t2, nil)
	if err != nil {
		t.Fatalf("client.Connect:%v", err)
	}
	defer cs.Close()
	type size struct {
		name  string
		bytes int
	}
	var sizes []size
	total := 0
	for tool, err := range cs.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatalf("列出工具:%v", err)
		}
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatalf("序列化 %s:%v", tool.Name, err)
		}
		sizes = append(sizes, size{tool.Name, len(raw)})
		total += len(raw)
	}
	slices.SortFunc(sizes, func(a, b size) int { return cmp.Compare(b.bytes, a.bytes) })
	if total > toolListBudget {
		t.Errorf("tools/list 共 %d bytes,超過預算 %d;最大的工具:%v", total, toolListBudget, sizes[:min(5, len(sizes))])
	}
	for _, s := range sizes {
		if s.bytes > toolBudget {
			t.Errorf("%s 有 %d bytes,超過單一工具預算 %d", s.name, s.bytes, toolBudget)
		}
	}
}
