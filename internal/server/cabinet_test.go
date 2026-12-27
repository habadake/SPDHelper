package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestCabinetReportPages(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.FormValue("deptUser") != "手术室" || calls == 2 && (r.FormValue("report1_cachedId") != "A_10" || r.FormValue("report1_currPage") != "2") {
			t.Error("incorrect report request")
		}
		fmt.Fprintf(w, `report1_getTotalPage() { return 2; }<input name=report1_cachedId value=A_10><input name=report1_currPage value="%d">`, calls)
		for _, v := range []string{fmt.Sprint(calls), "", "领用人", "100", "A&amp;B", "规格", "件", "厂家", "手术室", "2026-12-25&ensp;23:59:59"} {
			fmt.Fprintf(w, `<td class="report1_2">%s</td>`, v)
		}
	}))
	defer server.Close()
	rows, err := cabinetReport(context.Background(), server.Client(), server.URL, url.Values{"dept": {"h00a2org-811"}})
	if err != nil || len(rows) != 2 || rows[1][0] != "2" || rows[0][4] != "A&B" || rows[0][9] != "2026-12-25 23:59:59" {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
}
