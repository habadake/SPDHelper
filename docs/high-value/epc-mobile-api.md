# EPC 手机扫码接口

打开「高值管理 / EPC 追溯」，可输入一个或多个 EPC，或导入本地 XLS/XLSX（各工作表中名称包含
EPC、唯一码、高值码的列），也可拖放图片识别其中的多个条码或二维码。输入统一清洗为大写 E 加 15
位数字，重复或无效记录不会发起追溯请求。手机扫码提交后页面自动查询。

1. 电脑登录 SPDHelper，打开 EPC 追溯，点击「手机扫码接入」获取提交地址和 Bearer 凭证。手机应当访问部署机器的局域网 IP
   及监听端口（例如 `http://192.168.1.20:8080`），而非电脑自身的 localhost。
2. 手机识别后向 `POST /api/epc/scan` 发送 JSON，携带页面显示的凭证。

```http
POST /api/epc/scan HTTP/1.1
Host: 192.168.1.20:8080
Authorization: Bearer <页面显示的凭证>
Content-Type: application/json

{"epc":"E123456789012345"}
```

也支持一次提交多个码，例如 `{"epcs":["E123456789012345","e123456789012346"]}`。成功响应示例
`{"accepted":2,"epcs":["E123456789012345","E123456789012346"]}`。accepted 为新进入等待队列的有效码数，重复或格式无效的码会被忽略。HTTP
401 表示接收凭证无效，429 表示等待队列已满。TOKEN 按登录账号持久化，永久有效，退出登录、关闭页面或重启服务均不会改变
TOKEN。手机可以在电脑页面关闭时提交；等待队列会持久保存，登录同一账号并打开 EPC 追溯页面后自动查询。点击「重新生成
TOKEN」会随机生成新凭证，旧凭证立即失效。

手机扫码接口接收 EPC 并加入等待队列。单码提交还会立即查询追溯详情。电脑页面读取队列后，使用当前登录会话查询并显示结果。TOKEN
和等待队列保存在数据目录的 `epc-mobile.sqlite` 中。

### 单码扫码的追溯返回值

仍使用 `POST /api/epc/scan`，请求头与 TOKEN 保持一致。单个有效 EPC（清洗、去重后只剩一个）会立即查询 SPD，并在原来 `accepted`、
`epcs` 的基础上增加 `trace`。即使该 EPC 已在等待队列中，重复扫码仍返回最新追溯详情，此时 `accepted` 可以为 0。批量提交多个有效
EPC 时保持原有入队响应，不返回 `trace`。

成功响应示例（数据仅供接口开发演示）：

```json
{
  "accepted": 1,
  "epcs": ["E123456789012345"],
  "trace": {
    "success": true,
    "epc": "E123456789012345",
    "status": "已消耗",
    "warehouse": "手术库房",
    "stock_department": "库存科室",
    "billing_department": "计费科室",
    "execution_department": "",
    "ordering_department": "",
    "his_department": "",
    "material_id": "3194801",
    "material_name": "示例耗材",
    "specification": "规格",
    "manufacturer": "示例厂家",
    "price": "125.50",
    "price_source": "trace",
    "consumption_time": "2026-12-26 09:30:00",
    "patient_name": "示例患者",
    "patient_id": "123456",
    "inpatient_number": "123456",
    "goods_code": "",
    "batch_code": "",
    "batch_id": "",
    "nodes": [
      {
        "sequence": 1,
        "row_number": "1",
        "type": "采购",
        "bill_id": "B001",
        "filler_name": "制单人",
        "auditor": "",
        "time": "2026-12-25 10:00:00",
        "in_department": "库房",
        "out_department": "",
        "in_organization": "",
        "out_organization": "",
        "invoice_code": "",
        "invoice_number": "",
        "invoice_date": ""
      }
    ]
  }
}
```

- `status` 为 SPD 消耗状态，例如已消耗、未消耗、已退货。
- `warehouse` 为所在库房，`stock_department` 为库存科室，`billing_department` 为计费科室。
- `material_id` 为耗材数字 ID，`price` 为字符串（保留价格精度）。`price_source` 为 trace 时价格来自追溯响应，为 catalog
  时来自当前耗材目录。
- `nodes` 按 SPD 返回顺序排列，`sequence` 为整数序号。其余节点字段均为字符串；缺失字段为空字符串，没有节点时为 []。

手机 TOKEN 本身永久有效；首次登录 SPDHelper 成功后，服务会加密保存该账号原始密码，以便手机单码追溯独立登录
SPD。关闭页面、退出电脑端登录或重启服务不影响手机 TOKEN 的查询能力。原版
Cookie/鉴权过期时自动登录并重试一次。若没有保存过登录凭据或原版密码已变更导致无法重新登录，EPC 仍然进入持久等待队列，HTTP
200 响应中的 `trace.success` 为 false：

```json
{
  "accepted": 1,
  "epcs": ["E123456789012345"],
  "trace": {
    "success": false,
    "epc": "E123456789012345",
    "error_code": "spd_login_required",
    "message": "EPC 已接收，请先使用对应账号登录 SPDHelper 后重试追溯"
  }
}
```

`trace.error_code` 另有 `upstream_unavailable`（SPD 暂不可用）及 `trace_not_found`（未取得追溯数据）。手机端可依据
`trace.success` 展示详情或错误信息；已接受的 EPC 不会因即时追溯失败而丢失。

电脑端操作及接口对应关系见 [EPC 追溯](epc-trace.md)。
