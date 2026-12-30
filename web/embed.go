package web

import "embed"

//go:embed index.html app.js config-form.js change-bills.js pickers.js logistics.js logistics-catalog.js logistics-suppliers.js style.css material-cache.js materials-page.js material-change.js dept-import.js favicon.png epc.js consume.js consumption-summary.js xlsx.full.min.js zxing.min.js zxing_reader.wasm zxing-LICENSE.txt xlsx-LICENSE.txt
//go:embed soap.js spc-retry.js departments.js permissions.js scheduled-tasks.js
//go:embed purchase-orders.js
//go:embed workbook-export.js
//go:embed stock-classification.js secondary-stock.js level-stock.js level-adjust.js
var Files embed.FS
