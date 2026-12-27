package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

func (s *Server) queryEPC(ctx context.Context, login *spd.Session, epc string) (map[string]json.RawMessage, error) {
	return s.SPD.DoJSON(ctx, login, "GET", "/spdHERPService/stockPile/epcTracability?epc="+epc, nil)
}

func epcText(fields map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		raw := fields[key]
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) == nil {
			if strings.TrimSpace(value) != "" {
				return value
			}
			continue
		}
		var number json.Number
		if json.Unmarshal(raw, &number) == nil {
			return number.String()
		}
	}
	return ""
}

var epcMaterialSuffix = regexp.MustCompile(`(?:^|-)([0-9]+)$`)

func epcMaterialID(value string) string {
	if match := epcMaterialSuffix.FindStringSubmatch(value); match != nil {
		return match[1]
	}
	return value
}

func epcTraceFailure(epc, code, message string) map[string]any {
	return map[string]any{"success": false, "epc": epc, "error_code": code, "message": message}
}

func (s *Server) mobileEPCTrace(ctx context.Context, username, epc string) map[string]any {
	var login *spd.Session
	var id string
	var err error
	if sessions := s.Store.ForUsername(username); len(sessions) > 0 {
		login, id = sessions[0].Value, sessions[0].ID
	} else {
		login, err = s.SPD.AccountSession(ctx, username)
	}
	if err == nil {
		err = s.SPD.Validate(ctx, login)
	}
	var response map[string]json.RawMessage
	if err == nil {
		response, err = s.queryEPC(ctx, login, epc)
	}
	if errors.Is(err, spd.ErrAuth) {
		if id != "" {
			s.Store.Delete(id)
		}
		return epcTraceFailure(epc, "spd_login_required", "EPC 已接收，请先使用对应账号登录 SPDHelper 后重试追溯")
	}
	if err != nil {
		return epcTraceFailure(epc, "upstream_unavailable", "SPD 追溯查询暂时不可用，请稍后重试")
	}
	if id != "" {
		_ = s.Store.Update(id, login)
	}
	return s.formatMobileEPCTrace(ctx, epc, response)
}
func (s *Server) formatMobileEPCTrace(ctx context.Context, epc string, response map[string]json.RawMessage) map[string]any {
	var data map[string]json.RawMessage
	if epcText(response, "code") != "0" || json.Unmarshal(response["data"], &data) != nil || len(data) == 0 {
		message := epcText(response, "msg", "message")
		if message == "" {
			message = "未查询到 EPC 追溯数据"
		}
		return epcTraceFailure(epc, "trace_not_found", message)
	}
	status := strings.TrimSpace(epcText(data, "useStatus"))
	if status == "退货" {
		status = "已退货"
	}
	materialID := epcMaterialID(epcText(data, "goodsId"))
	manufacturer := epcText(data, "mfrsName", "hosMfrsName")
	price := epcText(data, "price", "goodsPrice", "unitPrice")
	priceSource := ""
	if price != "" {
		priceSource = "trace"
	}
	if s.Materials != nil && materialID != "" && (price == "" || manufacturer == "") {
		if filter, err := materials.ParseFilter(url.Values{"spd_id": {materialID}}); err == nil {
			if result, err := s.Materials.Search(ctx, filter); err == nil {
				for _, row := range result.Rows {
					if len(row) <= 16 || epcMaterialID(row[0]) != materialID {
						continue
					}
					if price == "" {
						price = row[11]
						if price != "" {
							priceSource = "catalog"
						}
					}
					if manufacturer == "" {
						manufacturer = row[16]
					}
					break
				}
			}
		}
	}
	var rawNodes []map[string]json.RawMessage
	_ = json.Unmarshal(data["traceablityNodes"], &rawNodes)
	nodes := make([]map[string]any, 0, len(rawNodes))
	for _, node := range rawNodes {
		if len(node) == 0 {
			continue
		}
		nodes = append(nodes, map[string]any{
			"sequence": len(nodes) + 1, "row_number": epcText(node, "rowNum"),
			"type": epcText(node, "inType"), "bill_id": epcText(node, "billId"),
			"filler_name": epcText(node, "fillerName"), "auditor": epcText(node, "auditor"),
			"time": epcText(node, "fillDate"), "in_department": epcText(node, "inDeptName"),
			"out_department": epcText(node, "outDeptName"), "in_organization": epcText(node, "inOrgName"),
			"out_organization": epcText(node, "outOrgName"), "invoice_code": epcText(node, "invoiceCode"),
			"invoice_number": epcText(node, "invoiceNumber"), "invoice_date": epcText(node, "invoiceDate"),
		})
	}
	return map[string]any{
		"success": true, "epc": epc, "status": status,
		"warehouse":            epcText(data, "stocName"),
		"stock_department":     epcText(data, "kcDeptName", "execDeptName", "stocName"),
		"billing_department":   epcText(data, "jfDeptName"),
		"execution_department": epcText(data, "execDeptName"),
		"ordering_department":  epcText(data, "kdDeptName", "applyDeptName"),
		"his_department":       epcText(data, "hisDeptName"),
		"material_id":          materialID, "material_name": epcText(data, "goodsName"),
		"specification": epcText(data, "goodsGg"), "manufacturer": manufacturer,
		"price": price, "price_source": priceSource, "consumption_time": epcText(data, "useDate"),
		"patient_name": epcText(data, "patientName"), "patient_id": epcText(data, "patientId", "patientInHosId"),
		"inpatient_number": epcText(data, "patientInHosId"), "goods_code": epcText(data, "goodsCode"),
		"batch_code": epcText(data, "batchCode"), "batch_id": epcText(data, "batchId"),
		"nodes": nodes,
	}
}
