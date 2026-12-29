package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"nimaime/spdhelper/internal/xlsx"
)

var detailLabels = map[string]string{
	"goods_id": "产品ID", "name": "产品名称", "spec": "规格", "dept": "计费科室", "used_at": "消耗时间",
	"third_kind": "产品三级分类", "unit": "单位", "price": "单价", "qty": "数量", "amount": "总金额",
	"manufacturer": "生产厂家", "second_kind": "产品二级分类", "bill": "单据号", "stock_dept": "库存科室",
	"mode": "采购模式", "charging": "是否收费", "supplier": "供应商", "expiry": "有效期", "batch": "批号",
	"certificate": "注册证号", "icd_code": "医保编码(27位)", "platform_code": "省平台编码", "his_code": "HIS编码",
	"delivery": "配送单号", "volume": "是否带量",
	"record_no": "病案号", "patient_name": "病人姓名",
}

func (s *Server) exportConsumptionDetail(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token  string   `json:"query_id"`
		Fields []string `json:"fields"`
	}
	service, session := s.detailRequest(w, r, &input)
	if service == nil {
		return
	}
	idx := s.getDetailIndex(w, session, input.Token)
	if idx == nil {
		return
	}
	columns := []string{"序号"}
	seen := map[string]bool{}
	for _, key := range input.Fields {
		label, ok := detailLabels[key]
		if !ok || seen[key] {
			detailFail(w, 400, "导出字段无效")
			return
		}
		seen[key] = true
		columns = append(columns, label)
	}
	if len(input.Fields) == 0 || len(idx.Keys) == 0 {
		detailFail(w, 400, "没有可导出的数据")
		return
	}
	select {
	case s.exportSlots <- struct{}{}:
		defer func() { <-s.exportSlots }()
	default:
		detailFail(w, 429, "有导出任务正在执行，请稍后重试")
		return
	}
	progress := s.startReportProgress(r, session, len(idx.Keys))
	defer progress.close()
	controller := http.NewResponseController(w)
	frozen := 0
	pinned := []string{"dept", "record_no", "patient_name", "stock_dept"}
	if len(input.Fields) >= len(pinned) && slices.Equal(input.Fields[:len(pinned)], pinned) {
		frozen = 1 + len(pinned) // Include the row number.
	}
	s.sendWorkbook(w, "SPD消耗明细表", func(file io.Writer) error {
		return xlsx.WritePaged(file, columns, len(idx.Keys), detailBatch, frozen, func(start, size int) ([][]string, error) {
			// Keep the timeout on each independent query while a large export makes progress.
			_ = controller.SetWriteDeadline(time.Now().Add(service.ExportTimeout + 30*time.Second))
			ctx, cancel := context.WithTimeout(r.Context(), service.ExportTimeout)
			defer cancel()
			rows, err := readDetailPage(ctx, service.DB, idx.Keys[start:start+size])
			if err != nil {
				return nil, err
			}
			data := make([][]string, len(rows))
			for i, row := range rows {
				values := make([]string, len(columns))
				values[0] = strconv.Itoa(start + i + 1)
				for j, key := range input.Fields {
					if value := row[key]; value != nil {
						values[j+1] = fmt.Sprint(value)
					}
				}
				data[i] = values
			}
			progress.update(start + len(rows))
			return data, nil
		})
	})
}
