package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestChangeBillActions(t *testing.T) {
	for _, tc := range []struct {
		name, mode, status, body, wantPath string
		wantStatus                         int
	}{
		{"delete saved", "delete", "10", `{"version":7}`, "delete", 200},
		{"delete rejected", "delete", "40", `{"version":7}`, "delete", 200},
		{"delete submitted", "delete", "20", `{"version":7}`, "", 409},
		{"stale version", "delete", "10", `{"version":6}`, "", 409},
		{"approve submitted", "approve", "20", `{"version":7,"review":"同意"}`, "update", 200},
		{"reject submitted", "reject", "20", `{"version":7,"review":"需修改"}`, "update", 200},
		{"reject without review", "reject", "20", `{"version":7,"review":" "}`, "", 400},
		{"approve effective", "approve", "30", `{"version":7}`, "", 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan string, 2)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/validate":
					fmt.Fprint(w, `{"code":0,"data":[]}`)
				case changePath + "getById/B123":
					fmt.Fprintf(w, `{"id":"B123","version":7,"status":%s,"maintainStatus":20,"subList":[{"hosGoodsId":"G1","oldValue":21,"newValue":20}]}`, tc.status)
				case changePath + "delete", changePath + "update":
					calls <- strings.TrimPrefix(r.URL.Path, changePath)
					var body map[string]json.RawMessage
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if string(body["id"]) != `"B123"` || string(body["version"]) != "7" {
						t.Errorf("unexpected bill identity: %s", body)
					}
					if tc.mode == "approve" {
						var date time.Time
						if string(body["status"]) != "30" || json.Unmarshal(body["expiredDate"], &date) != nil || string(body["review"]) != `"同意"` {
							t.Errorf("unexpected approval: %s", body)
						}
					}
					if tc.mode == "reject" && (string(body["status"]) != "40" || string(body["expiredDate"]) != "null" || string(body["review"]) != `"需修改"`) {
						t.Errorf("unexpected rejection: %s", body)
					}
					if tc.wantPath == "update" && (string(body["directlyThrowException"]) != "true" || !strings.Contains(string(body["subList"]), `"hosGoodsId":"G1"`)) {
						t.Errorf("missing original details: %s", body)
					}
					fmt.Fprint(w, `{"code":0,"data":null}`)
				default:
					t.Errorf("unexpected upstream request: %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer upstream.Close()
			var cfg config.Config
			cfg.SPD.BaseURL = upstream.URL
			cfg.SPD.TimeoutSeconds = 5
			cfg.SPD.ValidatePath = "/validate"
			cfg.SPD.ValidateMethod = "GET"
			store, err := session.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			id, err := store.Create(&spd.Session{Username: "test", Tag: "token", ExpiresAt: time.Now().Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			s := Server{SPD: &spd.Client{Config: cfg}, Store: store}
			request := httptest.NewRequest("POST", "/api/change-bills/B123/"+tc.mode, strings.NewReader(tc.body))
			request.SetPathValue("id", "B123")
			request.SetPathValue("mode", tc.mode)
			request.AddCookie(&http.Cookie{Name: cookieName, Value: id})
			response := httptest.NewRecorder()
			s.changeBillAction(response, request)
			if response.Code != tc.wantStatus {
				t.Fatalf("got %d, want %d: %s", response.Code, tc.wantStatus, response.Body.String())
			}
			gotPath := ""
			select {
			case gotPath = <-calls:
			default:
			}
			if gotPath != tc.wantPath || len(calls) != 0 {
				t.Fatalf("got upstream write %q, want %q", gotPath, tc.wantPath)
			}
		})
	}
}
