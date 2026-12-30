package server_test

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/server"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestSOAPInterfacesAndCalls(t *testing.T) {
	const spdNamespace = "urn:test:spd"
	const hrpNamespace = "http://service.hrp.apis.spd.gyqx/"
	operations := []string{"SPI101", "SPI201", "SPI103"}
	hrp := map[string]struct {
		columns  int
		dateKind string
		data     string
		want     string
	}{
		"goodsDict": {40, "", `{"CODE":"000123","pkMarbasclassCode":"AA03","highvalue":true}`, `{"Code":"000123","highvalue":"是","pk_marbasclass_code":"AA03"}`},
		"madeDict":  {4, "", `{"code":"001","NAME":"甲","creationTime":0}`, `{"CODE":"001","NAME":"甲","creationtime":"1970-01-01 00:00:00"}`},
		"provDict":  {10, "", `{"CODE":"P1","enableState":2}`, `{"code":"P1","enablestate":"已启用"}`},
		"deptDict":  {6, "", `{"name":"门诊","ENABLESTATE":3}`, `{"enablestate":"已停用","name":"门诊"}`},
		"settleDetail": {37, "记账", `{"case_nbr":"0035","MAKE_DATE":0,"price":1234567890123456789.01,"STORE":1,"res_field2":false,"new_column":"额外字段"}`,
			`{"MAKE_DATE":"1970-01-01 00:00:00","RES_FIELD2":"否","STORE":"后勤物资","case_nbr":"0035","new_column":"额外字段","price":"1234567890123456789.01"}`},
		"invoiceMain": {14, "收票", `{"pk_invoice":"0001","kprg":0,"JSYF":"2026-04,2026-05","res_field4":"a,b"}`,
			`{"JSYF":"2026-04,2026-05","KPRG":"1970-01-01","PK_INVOICE":"0001","RES_FIELD4":"a,b"}`},
		"invoiceDetail": {17, "收票", `{"PK INVOICE B ":"002","price":1.00002,"TAX AMOUNTS":0,"mfrs_id":"0003","name":"产品甲","NAME":"厂家乙"}`,
			`{"GOODS_NAME":"产品甲","NAME":"厂家乙","PK_INVOICE_B":"002","TAX_AMOUNTS":"0","UNIT_PRICE":"1.00002","code":"0003"}`},
	}
	wsdl := `<definitions xmlns="http://schemas.xmlsoap.org/wsdl/" xmlns:tns="urn:test:spd"
 xmlns:soap="http://schemas.xmlsoap.org/wsdl/soap/" xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test:spd">
 <types><xs:schema><xs:import namespace="urn:test:spd" schemaLocation="?xsd=1"/></xs:schema></types>`
	schema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test:spd">`
	port, binding := `<portType name="SPD">`, `<binding type="tns:SPD"><soap:binding/>`
	for _, op := range operations {
		wsdl += fmt.Sprintf(`<message name="%[1]sRequest"><part name="parameters" element="tns:%[1]s"/></message>`, op)
		port += fmt.Sprintf(`<operation name="%[1]s"><input message="tns:%[1]sRequest"/></operation>`, op)
		binding += fmt.Sprintf(`<operation name="%[1]s"><soap:operation soapAction="urn:%[1]s"/></operation>`, op)
		schema += fmt.Sprintf(`<xs:element name="%s"><xs:complexType><xs:sequence><xs:element name="requestJson"/></xs:sequence></xs:complexType></xs:element>`, op)
	}
	wsdl += port + "</portType>" + binding + "</binding></definitions>"
	schema += "</xs:schema>"

	type requestEnvelope struct {
		Body struct {
			Operation struct {
				XMLName xml.Name
				Args    []struct {
					XMLName xml.Name
					Value   string `xml:",chardata"`
				} `xml:",any"`
			} `xml:",any"`
		} `xml:"Body"`
	}
	soapResult := func(w http.ResponseWriter, payload string) {
		fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><response><return>`)
		_ = xml.EscapeText(w, []byte(payload))
		fmt.Fprint(w, `</return></response></s:Body></s:Envelope>`)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/validate":
			fmt.Fprint(w, `{"code":200,"data":[]}`)
		case r.Method == http.MethodGet && r.URL.RawQuery == "wsdl":
			fmt.Fprint(w, wsdl)
		case r.Method == http.MethodGet && r.URL.RawQuery == "xsd=1":
			fmt.Fprint(w, schema)
		case r.Method == http.MethodPost:
			var envelope requestEnvelope
			if err := xml.NewDecoder(r.Body).Decode(&envelope); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			op := envelope.Body.Operation
			if r.URL.Path == "/settle/service/ws" {
				if op.XMLName != (xml.Name{Space: hrpNamespace, Local: "spdApiServer"}) || len(op.Args) != 2 {
					t.Errorf("incorrect HRP request: %+v", op)
					w.WriteHeader(400)
					return
				}
				spec, ok := hrp[op.Args[0].Value]
				arg1 := ""
				if spec.dateKind != "" {
					arg1 = "2026-05-11~2026-06-10"
				}
				if !ok || op.Args[0].XMLName != (xml.Name{Local: "arg0"}) ||
					op.Args[1].XMLName != (xml.Name{Local: "arg1"}) || op.Args[1].Value != arg1 {
					t.Errorf("incorrect HRP arguments: %+v", op.Args)
				}
				soapResult(w, `{"code":0,"data":[`+spec.data+`]}`)
				return
			}
			if r.URL.Path != "/spd/service/ws" || op.XMLName.Space != spdNamespace || len(op.Args) != 1 ||
				op.Args[0].XMLName != (xml.Name{Local: "requestJson"}) || r.Header.Get("SOAPAction") != fmt.Sprintf(`"urn:%s"`, op.XMLName.Local) {
				t.Errorf("incorrect SPD request: %s %+v", r.URL, op)
				w.WriteHeader(400)
				return
			}
			var args map[string]json.RawMessage
			if err := json.Unmarshal([]byte(op.Args[0].Value), &args); err != nil {
				t.Error(err)
			}
			switch op.XMLName.Local {
			case "SPI101":
				if string(args["unique_code"]) != `"e-test\u0026code"` || string(args["dept_code"]) != `"0305"` {
					t.Errorf("incorrect SPI101 args: %s", op.Args[0].Value)
				}
			case "SPI201":
				if string(args["jf_qty"]) != `"1.25"` || string(args["jf_code"]) != `"000123"` {
					t.Errorf("incorrect SPI201 args: %s", op.Args[0].Value)
				}
			case "SPI103":
				var items []map[string]string
				if err := json.Unmarshal(args["list"], &items); err != nil || len(items) != 2 || items[1]["jf_id"] != "002" ||
					string(args["use_date"]) != `"2026-06-25 08:07:24"` {
					t.Errorf("incorrect SPI103 args: %s", op.Args[0].Value)
				}
			default:
				t.Errorf("unexpected operation %s", op.XMLName)
			}
			soapResult(w, `{"code":0,"message":"ok","data":{"remaining":7}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()

	c := testConfig(t, upstream.URL)
	c.SOAP.SPDWSDLURL = upstream.URL + "/spd/service/ws?wsdl"
	c.SOAP.HRPURL = upstream.URL + "/settle/service/ws"
	store, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Tag: "soap-test", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	app := server.New(c, store)
	request := func(method, path, body string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if auth {
			r.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	if res := request("GET", "/soap.js", "", false); res.Code != 200 || !strings.Contains(res.Body.String(), "renderSOAP") {
		t.Fatalf("missing embedded script: %d", res.Code)
	}
	if res := request("GET", "/api/soap/interfaces", "", false); res.Code != 401 {
		t.Fatalf("unauthenticated response code %d", res.Code)
	}
	res := request("GET", "/api/soap/interfaces", "", true)
	var catalog []struct {
		ID      string
		Fields  []struct{ Key, Label string }
		Columns []struct{ Key, Label string }
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &catalog) != nil || len(catalog) != len(operations)+len(hrp) {
		t.Fatalf("unexpected catalog %d %s", res.Code, res.Body.String())
	}
	for i, id := range operations {
		if catalog[i].ID != id {
			t.Fatalf("expected %s, got %s", id, catalog[i].ID)
		}
	}
	seen := map[string]bool{}
	for _, api := range catalog[len(operations):] {
		spec, ok := hrp[api.ID]
		if !ok || seen[api.ID] || len(api.Columns) != spec.columns {
			t.Fatalf("unexpected HRP definition: %+v", api)
		}
		seen[api.ID] = true
		t.Run(api.ID, func(t *testing.T) {
			keys := map[string]bool{}
			for _, field := range api.Columns {
				if field.Label == "" || field.Key == "" || keys[field.Key] {
					t.Fatalf("missing or duplicate field: %+v", field)
				}
				keys[field.Key] = true
			}
			params := "{}"
			if spec.dateKind != "" {
				if len(api.Fields) != 2 || api.Fields[0].Label != spec.dateKind+"开始日期" || api.Fields[1].Label != spec.dateKind+"结束日期" {
					t.Fatalf("incorrect date fields: %+v", api.Fields)
				}
				params = `{"start_date":"2026-05-11","end_date":"2026-06-10"}`
			} else if len(api.Fields) != 0 {
				t.Fatalf("unexpected parameters: %+v", api.Fields)
			}
			body := fmt.Sprintf(`{"interface":%q,"params":%s}`, api.ID, params)
			response := request("POST", "/api/soap/call", body, true)
			if response.Code != 200 || strings.TrimSpace(response.Body.String()) != `{"rows":[`+spec.want+`]}` {
				t.Fatalf("unexpected response %d %s", response.Code, response.Body.String())
			}
		})
	}

	for _, tc := range []struct {
		name string
		body string
		code int
		want []string
	}{
		{"SPI101", `{"interface":"SPI101","params":{"dept_code":"0305","unique_code":"e-test&code","fy_area":"1","fy_type":"1"}}`, 200, []string{`"remaining":"7"`, `"message":"ok"`}},
		{"SPI201", `{"interface":"SPI201","params":{"dept_code":"0208","jf_code":"000123","jf_qty":"1.25","fy_type":"1"}}`, 200, []string{`"code":"0"`}},
		{"SPI103", `{"interface":"SPI103","params":{"jf_bill_id":"001","dept_code":"0201","use_date":"2026-06-25T08:07:24"},"items":[{"jf_id":"001","jf_code":"L1","unique_code":"e1"},{"jf_id":"002","jf_code":"L2","unique_code":"e2"}]}`, 200, []string{`"remaining":"7"`}},
		{"Missing invoice date", `{"interface":"invoiceMain","params":{"start_date":"2026-05-11"}}`, 400, nil},
		{"Invalid invoice dates", `{"interface":"invoiceDetail","params":{"start_date":"2026-06-10","end_date":"2026-05-11"}}`, 400, nil},
		{"Invalid dates", `{"interface":"settleDetail","params":{"start_date":"2026-06-10","end_date":"2026-05-11"}}`, 400, nil},
		{"Missing billing detail", `{"interface":"SPI103","params":{"jf_bill_id":"001","dept_code":"0201","use_date":"2026-06-25T08:07"}}`, 400, nil},
		{"Unsupported interface", `{"interface":"unknown"}`, 400, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := request("POST", "/api/soap/call", tc.body, true)
			if response.Code != tc.code {
				t.Fatalf("expected %d, got %d %s", tc.code, response.Code, response.Body.String())
			}
			for _, value := range tc.want {
				if !strings.Contains(response.Body.String(), value) {
					t.Errorf("missing %s in %s", value, response.Body.String())
				}
			}
		})
	}
}
