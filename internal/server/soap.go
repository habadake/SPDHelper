package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const soapCallTimeout = 600 * time.Second

type soapField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
}

type soapInterface struct {
	ID      string       `json:"id"`
	Label   string       `json:"label"`
	Fields  []soapField  `json:"fields"`
	Items   []soapField  `json:"items,omitempty"`
	Columns []soapColumn `json:"columns,omitempty"`
	HRP     bool         `json:"-"`
}

var soapInterfaces = append([]soapInterface{
	{
		ID: "SPI101", Label: "SPD 高值库存校验（SPI101）",
		Fields: []soapField{
			{Key: "dept_code", Label: "科室编码", Required: true},
			{Key: "unique_code", Label: "唯一码", Required: true},
			{Key: "fy_area", Label: "费用区域", Required: true},
			{Key: "fy_type", Label: "费用类型", Required: true},
		},
	},
	{
		ID: "SPI201", Label: "SPD 低值库存校验（SPI201）",
		Fields: []soapField{
			{Key: "dept_code", Label: "科室编码", Required: true},
			{Key: "jf_code", Label: "计费编码", Required: true},
			{Key: "jf_qty", Label: "计费数量", Type: "quantity", Required: true},
			{Key: "fy_type", Label: "费用类型", Required: true},
		},
	},
	{
		ID: "SPI103", Label: "SPD 高值计费（SPI103）",
		Fields: []soapField{
			{Key: "jf_bill_id", Label: "计费单号", Required: true},
			{Key: "dept_code", Label: "科室编码", Required: true},
			{Key: "patient_in_hos_id", Label: "住院号"},
			{Key: "bed_num", Label: "床号"},
			{Key: "patient_id", Label: "患者 ID"},
			{Key: "sex", Label: "性别"},
			{Key: "fy_area", Label: "费用区域"},
			{Key: "cname", Label: "患者姓名"},
			{Key: "patient_in_mz_id", Label: "门诊号"},
			{Key: "tf_dept_code", Label: "退费科室编码"},
			{Key: "use_date", Label: "使用时间", Type: "datetime-local", Required: true},
		},
		Items: []soapField{
			{Key: "jf_id", Label: "计费 ID", Required: true},
			{Key: "jf_code", Label: "计费编码", Required: true},
			{Key: "unique_code", Label: "唯一码", Required: true},
		},
	},
}, hrpInterfaces...)

type soapInput struct {
	Interface string              `json:"interface"`
	Params    map[string]string   `json:"params"`
	Items     []map[string]string `json:"items"`
}

func (s *Server) soapInterfaces(w http.ResponseWriter, r *http.Request) {
	if s.requireSession(w, r) {
		respond(w, http.StatusOK, soapInterfaces)
	}
}

func (s *Server) soapCall(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	var input soapInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		respond(w, http.StatusBadRequest, map[string]string{"message": "接口参数格式无效"})
		return
	}
	index := slices.IndexFunc(soapInterfaces, func(api soapInterface) bool { return api.ID == input.Interface })
	if index < 0 {
		respond(w, http.StatusBadRequest, map[string]string{"message": "请选择有效的接口"})
		return
	}
	api := soapInterfaces[index]
	args, err := api.arguments(input)
	if err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(soapCallTimeout + 30*time.Second))
	raw, err := api.sendSOAP(r.Context(), s.Config.SOAP.SPDWSDLURL, s.Config.SOAP.HRPURL, args)
	if err != nil {
		respond(w, http.StatusBadGateway, map[string]string{"message": err.Error()})
		return
	}
	rows, err := api.responseRows(raw)
	if err != nil {
		respond(w, http.StatusBadGateway, map[string]string{"message": err.Error()})
		return
	}
	respond(w, http.StatusOK, map[string]any{"rows": rows})
}

func soapValues(fields []soapField, input map[string]string) (map[string]string, error) {
	values := make(map[string]string, len(fields))
	for _, field := range fields {
		value := strings.TrimSpace(input[field.Key])
		if field.Required && value == "" {
			return nil, fmt.Errorf("请填写%s", field.Label)
		}
		switch field.Type {
		case "date":
			if _, err := time.Parse(time.DateOnly, value); err != nil {
				return nil, fmt.Errorf("%s格式无效", field.Label)
			}
		case "datetime-local":
			t, err := time.Parse("2006-01-02T15:04:05", value)
			if err != nil {
				t, err = time.Parse("2006-01-02T15:04", value)
			}
			if err != nil {
				return nil, fmt.Errorf("%s格式无效", field.Label)
			}
			value = t.Format(time.DateTime)
		case "quantity":
			qty, err := strconv.ParseFloat(value, 64)
			if err != nil || qty <= 0 || strings.Trim(value, "0123456789.") != "" {
				return nil, fmt.Errorf("计费数量须为正数")
			}
		}
		values[field.Key] = value
	}
	return values, nil
}

func (api soapInterface) arguments(input soapInput) ([]string, error) {
	params, err := soapValues(api.Fields, input.Params)
	if err != nil {
		return nil, err
	}
	if api.HRP {
		if len(api.Fields) == 0 {
			return []string{api.ID, ""}, nil
		}
		start, end := params["start_date"], params["end_date"]
		if start > end {
			return nil, fmt.Errorf("结束日期不能早于开始日期")
		}
		return []string{api.ID, start + "~" + end}, nil
	}
	payload := make(map[string]any, len(params)+1)
	for k, v := range params {
		payload[k] = v
	}
	if len(api.Items) > 0 {
		if len(input.Items) == 0 {
			return nil, fmt.Errorf("请填写至少一条计费明细")
		}
		items := make([]map[string]string, 0, len(input.Items))
		for i, item := range input.Items {
			values, err := soapValues(api.Items, item)
			if err != nil {
				return nil, fmt.Errorf("计费明细第 %d 条：%w", i+1, err)
			}
			items = append(items, values)
		}
		payload["list"] = items
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return []string{string(body)}, nil
}

func (api soapInterface) responseRows(raw string) ([]map[string]string, error) {
	payload := json.RawMessage(strings.TrimSpace(raw))
	if len(payload) == 0 || !json.Valid(payload) {
		return nil, fmt.Errorf("接口返回的内容不是有效的 JSON")
	}
	var metadata map[string]json.RawMessage
	if payload[0] == '{' {
		var envelope map[string]json.RawMessage
		_ = json.Unmarshal(payload, &envelope)
		if api.HRP && soapCell(envelope["code"]) != "0" {
			message := soapCell(envelope["message"])
			if message == "" {
				message = soapCell(envelope["msg"])
			}
			if message == "" {
				message = "接口返回状态 " + soapCell(envelope["code"])
			}
			return nil, fmt.Errorf("%s查询失败：%s", api.Label, message)
		}
		if data, exists := envelope["data"]; exists && (api.HRP || data[0] == '[' || data[0] == '{') {
			payload = data
			if !api.HRP {
				delete(envelope, "data")
				metadata = envelope
			}
		} else if api.HRP {
			payload = json.RawMessage("null")
		}
	} else if api.HRP {
		return nil, fmt.Errorf("%s返回格式无效", api.Label)
	}
	rows := make([]map[string]string, 0)
	if string(payload) == "null" {
		return rows, nil
	}
	items := []json.RawMessage{payload}
	if payload[0] == '[' {
		_ = json.Unmarshal(payload, &items)
	}
	if len(items) == 0 && len(metadata) > 0 {
		items = []json.RawMessage{json.RawMessage("{}")}
	}
	columns := make(map[string]string, len(api.Columns))
	for _, column := range api.Columns {
		columns[hrpKey(column.Key)] = column.Key
	}
	for _, item := range items {
		row := make(map[string]string)
		for key, value := range metadata {
			row[key] = soapCell(value)
		}
		if item[0] != '{' {
			row["result"] = soapCell(item)
			rows = append(rows, row)
			continue
		}
		var object map[string]json.RawMessage
		_ = json.Unmarshal(item, &object)
		for key, value := range object {
			cell := soapCell(value)
			if api.HRP {
				normalized := hrpKey(key)
				if api.ID == "invoiceDetail" {
					normalized = invoiceDetailKey(key, normalized)
				}
				if column, known := columns[normalized]; known {
					key = column
					cell = hrpValue(normalized, cell)
				}
			}
			row[key] = cell
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func soapCell(value json.RawMessage) string {
	if len(value) == 0 || bytes.Equal(value, []byte("null")) {
		return ""
	}
	if value[0] == '"' {
		var text string
		_ = json.Unmarshal(value, &text)
		return text
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, value); err == nil {
		return compact.String()
	}
	return string(value)
}
