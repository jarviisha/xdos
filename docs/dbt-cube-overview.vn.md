# dbt và Cube trong xdos — mô hình và cách kiến trúc được áp dụng

Tài liệu này giải thích hai lớp giữa dữ liệu thô và màn hình — **dbt** (mô hình dữ liệu)
và **Cube** (lớp ngữ nghĩa) — và cách các nguyên tắc trong `ARCHITECTURE.vn.md` được
hiện thực trong chúng. Đọc `docs/core-model.md` khi cần grain và cột của từng bảng; tài
liệu này nói *tại sao* mọi thứ nằm ở chỗ nó nằm.

## 1. Đường đi của một con số

```
Hệ thống nguồn (REST / SOAP / SQL)
   │  xdos etl (Go) — passthrough, không parse, không map
   ▼
raw.records                 JSONB, append-only, bất biến
   │  dbt — SOURCE=<tên nguồn>
   ▼
stg.stg_*                   một hàng một thực thể, đúng hợp đồng cột (contract: enforced)
   │  dbt + cfg_* seeds
   ▼
core.dim_* / core.fact_*    grain cố định, quy tắc nghiệp vụ đã áp
   │  Cube — cube/model/cubes/*.yml
   ▼
Measures & dimensions       /cubejs-api/v1 — queryRewrite lọc theo branch
   │
   ▼
xdos-web                    tile trên cockpit
```

Mỗi lớp có đúng một việc, và ranh giới giữa chúng là thứ được bảo vệ:

| Lớp | Việc của nó | Không được làm |
|---|---|---|
| Go (`etl`) | lấy về, đặt vào `raw.records` nguyên vẹn | hiểu payload |
| `raw` | giữ mọi phiên bản của mọi bản ghi | sửa, xoá |
| `stg` | đưa payload về **hợp đồng staging** | quy tắc nghiệp vụ |
| `core` | grain cố định + quy tắc trong `cfg_*` | định nghĩa measure |
| Cube | định nghĩa measure, **một lần**, và scope | logic ETL |

Nguyên tắc 1 của kiến trúc — *một mapping sai là một lần rebuild, không phải một lần thu
thập lại* — chính là lý do Go không được hiểu payload: mọi quyết định về ý nghĩa dữ liệu
nằm trong dbt, nơi chạy lại được trong vài phút trên dữ liệu đã có.

## 2. Lớp dbt

### 2.1 Cách dự án được bố trí

```
dbt/
  dbt_project.yml          vars.provides, vars.derives — cấu hình của deployment
  models/staging/_stg_models.yml   HỢP ĐỒNG STAGING: cột + kiểu của mọi stg_*
  models/core/             13 fact + 7 dim — không thay đổi theo nguồn
  macros/                  provided(), latest_records(), account_role(), ...
  seeds/_seeds.yml         hình dạng của các cfg_* (khai một lần)
  tests/                   assert_* — các bài kiểm tra đối chiếu
tenants/<nguồn>/
  source.yml               mô tả nguồn cho collector
  models/staging/          stg_*.sql viết tay + generated/ (từ xdos dbt gen)
  seeds/cfg_*.csv          quy tắc nghiệp vụ CỦA deployment này
  macros/                  điều nguồn nói về chính nó (kho nào là shop nào)
```

`dbt_project.yml` đặt `../tenants/{{ env_var('SOURCE') }}/models` vào `model-paths` —
**chỉ nguồn đang build** nằm trên project. Hai nguồn sinh ra model cùng tên nên không thể
cùng tồn tại; thay vì một công tắc `+enabled` cho từng nguồn (thứ dễ quên), thư mục của
nguồn khác đơn giản là không có trên đường dẫn.

### 2.2 Staging: hợp đồng, không phải gợi ý

`_stg_models.yml` khai `contract: enforced` và `data_type` cho **mọi cột của mọi**
`stg_*`. `dbt build` dừng ngay tại model trả về thừa cột, thiếu cột, hoặc sai kiểu — trước
khi `core` đọc nó. Đây là "cấu hình" thật của dự án: mọi nguồn được kéo về hợp đồng này,
không bao giờ ngược lại.

Hai cách để một nguồn đến được hợp đồng, chọn theo từng thực thể:

- **Khai báo** — bản ghi của nguồn đã có sẵn một trường cho mỗi cột. Viết `fields:` trong
  `source.yml`, `xdos dbt gen` sinh `stg_*.sql` vào `generated/`.
- **Viết tay** — `stg_*.sql` trong `/data/sources/<nguồn>/models/`, hoặc lưu từ console, đọc `raw.records`
  qua macro `latest_records('<entity>')`. Đây là **lớp adapter** của dự án, và nó sống trong
  dbt chứ không phải trong Go.

`latest_records` mã hoá bốn quy tắc về *sự im lặng* của nguồn:

1. Chỉ lấy hàng mà **lần quét thành công cuối cùng** còn thấy — nguồn không phát tombstone,
   nên bản ghi bị xoá chỉ đơn giản là không xuất hiện nữa. Chưa có lần quét thành công nào
   → không có hàng, chứ không phải hàng cũ.
2. Chỉ lấy hàng **lần quét ấy có thể đã thấy** — một lần quét sau hỏng dở, hay đang chạy lúc
   build, đã ghi một phần; hàng nó ghi lần đầu (`first_seen_at` sau khi lần quét hoàn tất kết
   thúc) bị loại, hàng nó chỉ khẳng định lại thì giữ.
3. Mọi model của một lần build đọc **cùng một lần quét** — `xdos dbt prepare` truyền
   `scans_as_of`, và lần quét kết thúc sau mốc đó không được model nào đọc.
4. Chỉ lấy **phiên bản mới nhất** của mỗi id — `raw` là append-only, một bản ghi sửa ba lần
   là ba hàng, không lọc thì mọi join trong core nhân lên.

Staging **mang nguyên cả bốn slot định khoản** của một chứng từ (`posting1..4_debit/credit/
amount`). Slot nào là doanh thu, slot nào là giá vốn là quy tắc nghiệp vụ, và đoán
theo vị trí là sai: chỉ vài dòng ngoại lệ cũng đủ làm lệch doanh thu.

### 2.3 Core: grain cố định, quy tắc thay đổi

`fact_sales_line` là **một dòng hoá đơn, ở mọi nơi**. Cái thay đổi giữa các deployment
không phải grain mà là *quy tắc*, và quy tắc nằm trong các bảng `cfg_*` triển khai lưu từ console:

| Seed | Quyết định gì |
|---|---|
| `cfg_account_map` | tài khoản (theo prefix) → vai trò: `revenue`, `cogs`, `cash`, `bank`, `receivable`, `payable`, `inventory`, `closing`… |
| `cfg_status_map` | trạng thái chứng từ nào tính là doanh thu |
| `cfg_document_status` | trạng thái của đơn hàng / hoá đơn mua / công nợ |
| `cfg_customer_segment` | nhóm khách hàng nào là export / nội địa / nội bộ tập đoàn |
| `cfg_aging_bucket` | cách chia tuổi nợ |
| `cfg_calendar` | năm tài chính bắt đầu tháng nào |
| `cfg_code_label` | nhãn cho các mã trong danh mục |
| `cfg_target` | kế hoạch theo tháng / chi nhánh / chỉ tiêu |

Cách seed được áp là **fail-closed**: `fact_sales_line` `join` (không `left join`) vào
`cfg_status_map` — một trạng thái chưa ai phân loại thì bị loại, không thể lặng lẽ thành
doanh thu. Một tài khoản không có trong `cfg_account_map` thì không có vai trò, và một
posting không có vai trò thì không vào P&L.

Core có **13 fact và 7 dimension**. Fact chia làm hai họ theo cách chúng được xây:

- **Từ sổ chứng từ** (document-first): `fact_sales_line`, `fact_sales_order_line`,
  `fact_cash_movement`, `fact_gl_entry`, và — khi nguồn có sổ — `fact_ar_document`,
  `fact_ap_document`, `fact_purchase_line`, `fact_inventory_movement`.
- **Dẫn xuất từ sổ cái** (ledger-first): công nợ phải thu / phải trả, mua hàng, tồn kho
  khi nguồn **không có** sổ riêng — mỗi bút toán ghi nợ tài khoản phải thu là một chứng từ,
  mỗi ghi có là một lần giảm, áp theo *cũ nhất trước*, xuất phát từ số dư đầu kỳ
  (`ar_opening`). `assert_ar_open_matches_ledger` giữ số dư mở theo khách hàng khớp sổ cái
  đến từng đồng.

**Số dư luôn được dẫn xuất, không bao giờ thu thập**: số dư đầu kỳ nguồn khai + mọi
movement từ đó. Nhờ vậy số dư và movement không thể mâu thuẫn, và "cuối tháng 8" là một
hàng trong `fact_*_snapshot` / `fact_*_balance` chứ không phải tính ngược từ hôm nay.

### 2.4 Một core model chỉ được build khi nguồn cung cấp mọi thứ nó đọc

```sql
{{ config(enabled=provided('cash_movement', 'cash_opening')) }}
```

`provided()` đọc `vars.provides` — danh sách thực thể staging mà nguồn cung cấp, do
`xdos dbt prepare` đọc từ các model nguồn có. Thiếu một thực thể → model **không tồn tại**: không
bảng, không cube, không tile. Không phải bảng rỗng — vì bảng rỗng qua được mọi test đếm
bằng không và hiện một màn hình toàn số 0.

Tương tự, `derives()` đọc `vars.derives`: một nguồn phải *tuyên bố* sổ cái của nó đủ để dẫn
xuất công nợ / mua hàng / tồn kho. Không bao giờ suy ra từ việc có sổ cái, vì một quy tắc
áp lên sổ cái không đủ điều kiện cho ra một bảng đầy số hợp lý mà sai. Ví dụ:
sổ cái xuất thành phẩm mà không nhập bút nào sẽ cho tồn kho dẫn xuất âm, nên nguồn đó không
khai `stock`.

Đây là cách **NFR-4** được giữ: thêm một nguồn là thêm cấu hình và
staging của nguồn đó; `provides` đọc từ các model nó có, `derives` khai trong `source.yml`. Không sửa file nào trong `dbt/models/core/`.

### 2.5 Các bài kiểm tra: tripwire, không phải unit test

`dbt/tests/assert_*.sql` không kiểm tra code — chúng kiểm tra *con số*:

- `assert_core_reconciles_to_staging` tính lại tiền từ staging theo **một hình khác** với
  cách model dùng, fail nếu lệch quá một đồng. Là thứ duy nhất trong repo bắt được một
  prefix trong `cfg_account_map` chồng lên prefix khác — lỗi này đếm đôi bút toán.
- `assert_sales_reconciles_to_ledger` — dòng bán hàng đã ghi sổ khớp sổ cái từng đồng, từng
  tháng.
- `assert_gl_journal_balances` — mỗi bút toán cân.
- `assert_cash_balance_not_negative` — không tài khoản tiền nào đi âm.
- `assert_core_not_empty` — bảng được build thì phải có hàng.

Hai fixture — `dbt/fixtures/fixture/` (nguồn có mọi sổ) và `dbt/fixtures/fixture_ledger/` (chỉ sổ cái
và số dư đầu kỳ) — là hợp đồng dưới dạng hàng inline, và `SOURCE=fixture dbt build` trên
database trống là cách chứng minh cả core biên dịch (204 node) mà không cần collector.

## 3. Lớp Cube

### 3.1 Một measure định nghĩa đúng một lần

Cube là nơi **duy nhất** định nghĩa measure. `fact_gl_entry` có cột `account_role` và
`is_closing`; `net_revenue`, `gross_profit`, `operating_profit`, `net_profit` được viết
trong `cube/model/cubes/general_ledger.yml`, không có trong dbt. Chia logic nghiệp vụ ra
hai nơi là một chế độ hỏng-im-lặng đã biết mà không có bộ phát hiện tự động nào — nên quy
tắc là không chia.

Mỗi fact có một cube; 13 fact cube, 6 dimension cube (`Accounts`, `Customers`, `Items`,
`Suppliers`, `Warehouses`, `Branches`). Hai fact settlement không có cube — không tile nào
đọc từng lần thanh toán một.

### 3.2 Không bao giờ join hai fact cube

```yaml
joins:
  - name: Customers          # dimension — được
    relationship: many_to_one
```

Fact cube chỉ join **dimension** cube. Join hai fact nhân measure qua join và trả về con số
sai với HTTP 200. Vì thế các tỷ số cần hai fact — attainment (doanh thu / kế hoạch), DSO,
DPO, DIO, chu kỳ chuyển đổi tiền — không phải measure; `docs/api-contract.md` ghi công thức
và `xdos-web` chia ở phía client từ hai truy vấn.

### 3.3 Scope: `queryRewrite` là nơi duy nhất quyết định ai thấy hàng nào

`cube/cube.js` chỉ export ba hook, vì Cube kiểm tra option nghiêm ngặt và từ chối khởi
động khi thấy thứ nó không biết. Logic nằm trong `cube/scope.js`:

- **`SCOPED_CUBES`** — mỗi fact cube và chiều scope của nó (`Sales.branch_id`…). Token mang
  `branchScope`; `queryRewrite` đẩy filter `branch_id in (...)` lên **mọi cube mà truy vấn
  chạm** — kể cả cube chỉ xuất hiện trong filter hay time dimension. Không đẩy lên cube
  truy vấn *không* chạm, vì Cube sẽ kéo cube đó vào bằng left join và nhân measure.
- Token **không có scope** → ném lỗi, không phải "không giới hạn". Token `*` là
  unrestricted với filter, nhưng không được miễn phép cộng.
- **`SNAPSHOT_CUBES`** — `CashBalances`, `ReceivablesAging`, `PayablesAging`,
  `InventoryBalances`: một hàng mỗi mốc thời gian. Cộng qua các mốc không phải aggregate mà
  là phép nhân — mười hai số dư cuối tháng cộng lại là 12 lần tiền. Cube không có kiểu
  measure nào biết điều này, nên truy vấn bị **từ chối** trừ khi nó ghim một mốc (filter
  `equals` trên `snapshot_date`, `is_current = true`, hay breakdown theo ngày / tháng).
- **`contextToAppId`** — namespace biên dịch theo tenant; **`scheduledRefreshContexts`** —
  để refresh nền chạy trong cùng namespace với truy vấn thật.

Một fact cube quên khai trong `SCOPED_CUBES` sẽ được phục vụ **không lọc cho mọi người**.
`xdos rls verify --cube` đọc model và fail nếu một cube trên `core.fact_%` thiếu ở
`SCOPED_CUBES`, hoặc một cube trên `core.fact_%_balance` / `_snapshot` thiếu ở
`SNAPSHOT_CUBES`. Quy ước đặt tên bảng chính là thứ cho phép kiểm tra này mà không cần
một danh sách thứ hai.

### 3.4 Hợp đồng API

`docs/api-contract.md` là thứ `xdos-web` build dựa vào. Tên measure và dimension là
**chỉ-thêm**: đổi tên hay xoá đi qua một release deprecation và tăng `SchemaContract`. Ba
cube — `CashBalances`, `InventoryMovements`, `Purchases` — còn **provisional** cho tới khi
một deployment build được bảng thật; đưa lên trên tiêu đề provisional là hành động khoá
tên.

## 4. Kiến trúc được áp dụng thế nào — bảng đối chiếu

| Nguyên tắc | Hiện thực trong dbt / Cube |
|---|---|
| ETL không hiểu payload | mọi `stg_*.sql` đọc `payload ->> '...'`; Go chỉ có `internal/contract` giữ *tên* thực thể |
| Mô hình cố định, nguồn uốn theo | `_stg_models.yml` `contract: enforced`; `xdos source conform` kiểm tra 6 thực thể bắt buộc |
| Grain cố định, quy tắc thay đổi | core không biết tenant; `cfg_*.csv` trong `tenants/<nguồn>/seeds/` |
| Fail-closed | `provided()` → model không tồn tại; `join` chứ không `left join` vào seed; token không scope → lỗi |
| NFR-4: thêm nguồn không sửa core | `provides`/`derives` một dòng, `SCOPED_CUBES` một dòng, còn lại là thư mục mới |
| Measure định nghĩa một lần | P&L viết ở `general_ledger.yml`, dbt chỉ gắn vai trò |
| Không join hai fact | join chỉ tới dimension; tỷ số hai-cube tính ở client theo công thức trong hợp đồng |
| Snapshot không cộng qua mốc | `SNAPSHOT_CUBES` + `pinsOneSnapshot` trong `queryRewrite` |
| Số dư dẫn xuất, không thu thập | `fact_cash_balance`, `fact_*_aging_snapshot` = đầu kỳ + movement |
| Bộ phát hiện cho từng chế độ hỏng im lặng | `assert_core_reconciles_to_staging`, `rls verify --cube`, `assert_cash_balance_not_negative` |
| Rebuild toàn bộ, không incremental | mọi `core` là `materialized: table`; grant `cube_reader` khai trong `dbt_project.yml` để sống qua swap |

## 5. Ví dụ: dòng tiền, từ nguồn đến tile

Để cockpit hiện được dòng tiền và số dư tiền, một nguồn cần:

1. **`cash_movement`** (bắt buộc) — mỗi *vế* của mỗi bút toán trên phiếu thu / chi một
   hàng, với `cash_account_code`, `counterpart_account_code`, `direction`, `amount`,
   `branch_id`. Staging mang *cả hai vế* và không quyết vế nào là tiền: một phiếu chi có thể
   trả nhà cung cấp thẳng từ tài khoản vay, một chuyển khoản giữa hai két là cả ra lẫn vào.
2. **`cfg_account_map`** — tài khoản nào là `cash` / `bank`. `fact_cash_movement` giữ lại
   những vế rơi vào tài khoản có vai trò đó, ký dấu, và gắn `counterpart_role` — nhờ đó
   `CashMovements` tách được `collections` (đối ứng `receivable`), `supplier_payments`
   (đối ứng `payable`) và `transfers` (đối ứng cũng là tiền).
3. **`cash_opening`** (tuỳ chọn) — số dư từng tài khoản tiền ngày sổ bắt đầu. Có nó thì
   `fact_cash_balance` và `CashBalances` tồn tại; không có thì tile số dư **vắng mặt**, không
   hiện 0. Mở tại 0 khi thực tế có số dư thì tài
   khoản tiền xuống âm, và `assert_cash_balance_not_negative` từ chối.

Câu hỏi thứ ba không phải kỹ thuật: người giữ sổ phải đưa con số. Kiến trúc để chỗ trống cho nó
thay vì đoán.
