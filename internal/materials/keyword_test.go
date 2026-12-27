package materials

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestCombinedKeywordUsesSourceOrGroup(t *testing.T) {
	f, e := ParseFilter(url.Values{"keyword": {"000123"}, "supplier_id": {"prov-001"}, "enabled": {"yes"}})
	if e != nil {
		t.Fatal(e)
	}
	query, args := sourceQuery(f)
	want := []any{"%000123%", "%000123%", "%000123%", "prov-001"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("统一搜索参数错误: %#v", args)
	}
	group := "(hgi.goods_name LIKE ? ESCAPE '!' OR hgi.goods_gg LIKE ? ESCAPE '!' OR CAST(CAST(SUBSTRING_INDEX(hgi.id, '-', -1) AS SIGNED) AS CHAR) LIKE ? ESCAPE '!') AND hgi.prov_id = ?"
	if !strings.Contains(query, group) || !strings.Contains(query, "hgi.flag = '1'") {
		t.Fatal("统一搜索没有按来源 OR 组合或丢失其他条件")
	}
	for _, keyword := range []string{"导管%_!", "9223372036854775808", "-1"} {
		query, args = sourceQuery(Filter{Keyword: keyword})
		if len(args) != 3 || strings.Contains(query, "AS SIGNED) = ?") {
			t.Fatal("统一关键字未对全部三个字段执行包含匹配")
		}
	}
	_, args = sourceQuery(Filter{Keyword: "导管%_!"})
	if args[0] != "%导管!%!_!!%" || args[1] != args[0] || args[2] != args[0] {
		t.Fatal("统一输入中的通配符未按字面匹配")
	}
	if _, e = ParseFilter(url.Values{"keyword": {strings.Repeat("a", 501)}}); e == nil {
		t.Fatal("接受了过长统一输入")
	}
}
