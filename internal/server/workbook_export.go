package server

import (
	"mime"
	"net/http"
	"time"
)

func setWorkbookHeaders(w http.ResponseWriter, name string) {
	now := time.Now().In(time.FixedZone("CST", 8*60*60))
	filename := name + "_" + now.Format("20060102_150405") + ".xlsx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
}
