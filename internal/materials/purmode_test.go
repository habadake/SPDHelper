package materials

import (
	"net/url"
	"strings"
	"testing"
)

func TestMaterialTypeSourceFilter(t *testing.T) {
	for _, mode := range []string{"", "10", "20", "60"} {
		f, err := ParseFilter(url.Values{"pur_mode": {mode}})
		if err != nil {
			t.Fatal(err)
		}
		query, args := sourceQuery(f)
		if mode == "" {
			if len(args) != 0 || strings.Contains(query, "hgi.pur_mode = ?") {
				t.Fatal("全部类型不应增加限制")
			}
			continue
		}
		if !strings.Contains(query, "FROM hos_goods_info hgi WHERE hgi.pur_mode = ?") || len(args) != 1 || args[0] != mode {
			t.Fatalf("类型筛选错误: %s", mode)
		}
	}
	if _, err := ParseFilter(url.Values{"pur_mode": {"99"}}); err == nil {
		t.Fatal("无效类型被接受")
	}
}
