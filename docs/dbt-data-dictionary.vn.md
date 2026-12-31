# Từ điển dữ liệu dbt — bảng, trường và mục đích

Mọi bảng dbt tạo ra, theo thứ tự dữ liệu chảy qua: `raw` → `cfg_*` (seed) → `stg` → `core`.
Nguồn sự thật là `dbt/models/staging/_stg_models.yml` (hợp đồng staging, enforced),
`dbt/models/core/*.sql` và `dbt/seeds/_seeds.yml`; tài liệu này là bản đọc được của chúng.
Đọc `docs/dbt-cube-overview.vn.md` để hiểu *tại sao* các lớp được chia như vậy.

Quy ước:

- **Kiểu**: `text`, `date`, `timestamptz`, `numeric` (không khai precision — mỗi nguồn giữ scale
  của hệ thống nó), `integer`, `boolean`.
- **`branch_id`** xuất hiện trên mọi fact: là **chiều scope** — RLS và `queryRewrite` lọc trên nó.
- **`fetched_at`** là cột cuối của mọi `stg_*` và hầu hết fact: thời điểm collector lấy bản ghi.
- Cột ghi **(khoá)** có test `unique` + `not_null`; cột ghi **(bắt buộc)** có `not_null`.
- Với `stg_*`, "nguồn cần" là điều nguồn phải cho ra để điền được cột; với `core`, "tính từ" là
  công thức.

---

## 1. Schema `raw` — do Go tạo, dbt chỉ đọc

| Bảng | Một hàng là | Cột chính |
|---|---|---|
| `raw.records` | một phiên bản của một bản ghi nguồn | `source`, `entity`, `external_id`, `payload jsonb`, `payload_hash`, `first_seen_at`, `fetched_at`; unique `(source, entity, external_id, payload_hash)` |
| `raw.sync_state` | watermark của một entity | `(source, entity)` → vị trí quét |
| `raw.sync_log` | một lần quét | `entity`, `started_at`, `status` |

Append-only, bất biến; trạng thái duy nhất không khôi phục được. Macro `latest_records('<entity>')`
là cách mọi `stg_*` đọc nó: chỉ lấy hàng mà lần quét `status = 'ok'` gần nhất còn thấy, và chỉ
phiên bản `fetched_at` mới nhất của mỗi `external_id`.

---

## 2. Seeds `cfg_*` — quy tắc nghiệp vụ của deployment

Mỗi triển khai lưu bộ của mình từ console; hình dạng khai một lần trong `dbt/seeds/_seeds.yml`. Mọi cột
`note` là ghi chú tự do cho người đọc, không được code đọc.

| Seed | Cột | Dùng bởi | Mục đích |
|---|---|---|---|
| `cfg_account_map` | `account_prefix`, `role`, `note` | `fact_sales_line`, `fact_gl_entry`, `fact_cash_movement`, `dim_account`, mọi dẫn xuất từ sổ cái | Tài khoản (khớp theo **prefix**) có vai trò gì: `revenue`, `revenue_deduction`, `cogs`, `selling_expense`, `admin_expense`, `financial_income/expense`, `other_income/expense`, `income_tax`, `closing`, `cash`, `bank`, `receivable`, `payable`, `inventory`, `tax`… Prefix chồng nhau → đếm đôi; `assert_core_reconciles_to_staging` bắt được. |
| `cfg_status_map` | `status_raw`, `is_revenue`, `is_posted`, `note` | `fact_sales_line` | Trạng thái chứng từ bán nào tính là doanh thu, và đã ghi sổ chưa. Trạng thái không có trong seed → dòng bị loại (join, không left join). |
| `cfg_document_status` | `document`, `status_raw`, `is_counted`, `note` | `fact_sales_order_line`, `fact_purchase_line`, công nợ từ sổ chứng từ | Trạng thái nào của `sales_order` / `purchase_invoice` / `ar` / `ap` được đếm. |
| `cfg_customer_segment` | `group_prefix`, `segment`, `label`, `note` | `dim_customer` | Nhóm khách (theo prefix, dài nhất thắng) → `export` / `domestic` / `internal` / `other`. Khách không khớp → segment null → `assert_every_sale_has_segment` đỏ. |
| `cfg_code_label` | `field`, `code`, `label` | `dim_customer`, `dim_branch` | Nhãn tiếng người cho các mã danh mục (`branch_id`, `channel_code`, `region_code`, `customer_type_code`, `suspended_code`). Không có nhãn → hiện mã. |
| `cfg_aging_bucket` | `bucket`, `days_from`, `days_to`, `label` | `fact_*_document`, `fact_*_aging_snapshot` | Chia tuổi nợ. Phải liên tục — `assert_aging_buckets_contiguous`. |
| `cfg_calendar` | `key`, `value`, `note` | `dim_date` | `fiscal_year_start_month`, `week_start_dow`, `history_start`. |
| `cfg_target` | `period`, `branch_id`, `metric`, `value` | `fact_target` | Kế hoạch theo tháng / đơn vị / chỉ tiêu. Được phép rỗng. |

Ngoài `cfg_*`, `seeds/` của một nguồn có thể chứa **file số dư đầu kỳ** (`ar_opening`,
`cash_opening`…) đọc qua macro `opening_from_seed`; macro ghim cột, ép kiểu về hợp đồng và từ
chối file rỗng.

---

## 3. Schema `stg` — hợp đồng staging (20 thực thể)

Mỗi model chỉ được build khi trả về **đúng** các cột này với **đúng** kiểu. Sáu thực thể
**bắt buộc** để một nguồn được chấp nhận: `gl_entry`, `account`, `invoice_line`, `customer`,
`cash_movement`, và phải thu dưới dạng `ar_document` **hoặc** `gl_entry + ar_opening`.

### 3.1 Danh mục

#### `stg_customer` — một khách hàng / đối tác

| Cột | Kiểu | Mục đích |
|---|---|---|
| `customer_id` | text | mã khách trong nguồn |
| `customer_name`, `address`, `tax_code` | text | |
| `customer_group_code` | text | nhóm khách — đầu vào của `cfg_customer_segment` |
| `customer_type_code`, `channel_code`, `region_code`, `suspended_code` | text | mã danh mục, gắn nhãn qua `cfg_code_label` |
| `source_modified_at` | timestamptz | thời điểm nguồn sửa bản ghi, nếu nguồn có |
| `payment_terms_days` | integer | số ngày từ ngày chứng từ đến hạn; **công nợ dẫn xuất từ sổ cái lấy hạn từ đây** vì sổ cái không biết hạn |

#### `stg_supplier` — một nhà cung cấp

`supplier_id` (khoá), `supplier_name`, `tax_code`, `supplier_group_code`, `is_active` boolean,
`payment_terms_days` integer — gương của khách hàng, giữ riêng vì là hai danh mục khác nhau
trong hầu hết nguồn.

#### `stg_item` — một mặt hàng

`item_id` (khoá), `item_name`, `item_group_code`, `uom`, `is_active`.

#### `stg_warehouse` — một kho **của một đơn vị**

| Cột | Mục đích |
|---|---|
| `warehouse_id` (khoá) | mang cả đơn vị: một nguồn giữ tồn theo đơn vị sẽ báo cùng mã kho dưới nhiều đơn vị với số dư khác nhau |
| `warehouse_name` | |
| `branch_id` (bắt buộc) | cách một con số tồn kho có được chiều scope |

#### `stg_account` — một tài khoản kế toán

`account_code` (khoá), `account_name`, `parent_code`, `is_active`. Vai trò *không* ở đây — ở
`cfg_account_map`.

### 3.2 Sổ cái và bán hàng

#### `stg_gl_entry` — một **dòng tài khoản** của một bút toán

Mỗi bút toán nguồn trả về thành hai hàng: vế nợ và vế có. Mọi bút toán cân theo cách xây dựng,
nên `assert_gl_journal_balances` thực chất là test của việc thu thập.

| Cột | Kiểu | Mục đích |
|---|---|---|
| `gl_line_id` | text (khoá) | |
| `journal_id` | text | gom các dòng của cùng bút toán — `fact_gl_entry` cần nó để nhận diện bút toán kết chuyển |
| `line_no` | integer | |
| `posting_date` | date (bắt buộc) | |
| `account_code` | text (bắt buộc) | |
| `debit_amount`, `credit_amount` | numeric | giữ hai cột như sổ cái giữ |
| `partner_id` | text | khách / NCC trên dòng — công nợ dẫn xuất đi theo cột này |
| `branch_id` | text (bắt buộc) | |
| `doc_type`, `doc_ref` | text | mã loại và số chứng từ gốc — đối chiếu bán hàng ↔ sổ cái đọc `doc_type` |
| `currency`, `fx_rate`, `memo` | | |
| `item_id`, `warehouse_id`, `qty` | text, text, numeric | **chỉ khi hệ thống ghi tồn kho qua sổ cái**: mặt hàng, kho và lượng dòng đó dịch chuyển; null ở mọi dòng khác. Là thứ cho phép dẫn xuất tồn kho và mua hàng từ sổ cái |

#### `stg_invoice_line` — một **dòng hoá đơn bán**

Chỉ chuẩn hoá kỹ thuật; **không** quy tắc nghiệp vụ; bốn slot định khoản đi qua nguyên vẹn.

| Nhóm | Cột | Mục đích |
|---|---|---|
| Khoá & chứng từ | `invoice_line_id` (khoá), `invoice_no`, `line_no`, `doc_type`, `invoice_series`, `doc_date` (bắt buộc) | `invoice_line_id` là id giao dịch của nguồn, unique qua các bảng tháng mà API gộp lại |
| Ai / ở đâu | `customer_id`, `customer_name`, `branch_id` (bắt buộc), `item_id`, `item_name`, `warehouse_id`, `description` | |
| Trạng thái | `status_raw` | trạng thái thô của nguồn; `cfg_status_map` quyết định |
| Tiền tệ | `currency` (VND/USD), `fx_rate`, `fx_rate_accounting` | mọi số tiền tồn tại ở hai tiền tệ |
| Lượng | `qty` (bắt buộc), `uom`, `qty_base`, `uom_base`, `uom_factor` | |
| Định khoản | `posting1..4_debit`, `posting1..4_credit`, `posting1..4_amount`, `posting1..2_amount_fx` | **slot nào là doanh thu / giá vốn là quy tắc**; không đoán theo vị trí |
| Giá | `priced_amount`, `priced_amount_fx`, `unit_price`, `unit_price_fx`, `vat_amount` | |
| Liên kết | `return_doc_no`, `return_line_no` | hàng trả về trỏ tới dòng bán gốc — `assert_return_references_resolve` |
| | `order_line_id` | dòng đơn hàng mà dòng hoá đơn này giao; null nếu nguồn không nối. Cách một nguồn không bao giờ đóng đơn bằng tay biết đã giao gì |

#### `stg_sales_order_line` — một dòng đơn hàng bán

| Cột | Mục đích |
|---|---|
| `order_line_id` (khoá), `order_id`, `line_no` integer | |
| `order_date` (bắt buộc), `promised_date` | booking theo `order_date`; trễ hẹn theo `promised_date` |
| `customer_id`, `branch_id` (bắt buộc), `item_id` | |
| `qty_ordered` (bắt buộc), `qty_delivered` | backlog = hiệu hai cột |
| `unit_price`, `line_amount`, `line_amount_orig`, `currency`, `fx_rate` | |
| `status_raw` | `open` / `closed` / `cancelled` — đã chuẩn hoá ở staging vì hợp đồng ghim giá trị |

#### `stg_purchase_line` — một dòng hoá đơn mua

`purchase_line_id`, `invoice_id`, `line_no` integer, `doc_date`, `supplier_id`, `branch_id`,
`warehouse_id`, `item_id`, `qty`, `uom`, `net_amount`, `net_amount_orig`, `vat_amount`,
`currency`, `fx_rate`, `status_raw`. Nguồn không có sổ mua có thể dẫn xuất từ sổ cái
(`derives: purchases`).

### 3.3 Tiền

#### `stg_cash_movement` — một **vế** của một bút toán trên phiếu thu / chi

Mang **cả hai vế**; vế nào là tiền là quyết định của `cfg_account_map`, lấy ở core.

| Cột | Kiểu | Mục đích |
|---|---|---|
| `cash_movement_id` | text (khoá) | id chứng từ + slot + vế |
| `movement_date` | date (bắt buộc) | |
| `cash_account_code` | text | tài khoản ở vế này |
| `counterpart_account_code` | text | tài khoản ở vế kia — vai trò của nó nói tiền đến từ khách, đi tới NCC, hay chỉ chuyển két |
| `direction` | text | `in` (vế nợ) / `out` (vế có) |
| `amount`, `amount_orig` | numeric | tiền VND và tiền nguyên tệ |
| `currency` (VND/USD/EUR), `fx_rate` | | |
| `partner_id`, `branch_id` (bắt buộc) | text | |
| `doc_type`, `doc_ref`, `memo` | text | để drill-down |

#### `stg_cash_opening` — số dư một tài khoản tiền ngày sổ bắt đầu

`cash_account_code`, `branch_id`, `as_of_date`, `balance`. Không có nó → không có
`fact_cash_balance`. Chưa nguồn thật nào cung cấp được (số 0 làm sổ đi âm).

### 3.4 Công nợ

Hai đường: nguồn có sổ công nợ (`*_document` + `*_settlement`) hoặc chỉ sổ cái + số dư đầu kỳ
(`*_opening`). Phải trả là gương của phải thu, `supplier_id` thay `customer_id`.

#### `stg_ar_document` / `stg_ap_document` — một chứng từ công nợ

`ar_document_id`, `doc_type`, `doc_no`, `doc_date`, `due_date`, `customer_id`, `branch_id`,
`currency`, `fx_rate`, `total_amount`, `total_amount_orig`, `paid_amount`, `last_settled_at`,
`status_raw`. Credit memo mang tổng **âm**, nên số dư mở của khách là một phép cộng thường.

#### `stg_ar_settlement` / `stg_ap_settlement` — một lần thanh toán của một chứng từ

`ar_settlement_id`, `ar_document_id`, `settled_at`, `amount`.

#### `stg_ar_opening` / `stg_ap_opening` — số dư công nợ của một đối tác ngày sổ bắt đầu

| Cột | Mục đích |
|---|---|
| `customer_id` (bắt buộc), `branch_id` (bắt buộc) | unique theo cặp |
| `as_of_date` (bắt buộc) | ngày lịch sử của nguồn bắt đầu |
| `balance` (bắt buộc) | **có dấu** — âm khi khách đang dư có |

**Bắt buộc** cho đường sổ cái: không có nó, mọi phiếu thu sau ngày mở trông như trả cho một hoá
đơn hệ thống còn giữ, và tuổi nợ đọc đẹp hơn sự thật. Nguồn mở tại 0 khai một model **rỗng
tường minh**; nguồn có số đặt file vào `seeds/` và đọc qua `opening_from_seed`.

### 3.5 Tồn kho

#### `stg_inventory_movement` — một giao dịch kho

`inventory_movement_id`, `movement_date`, `warehouse_id`, `item_id`, `movement_type`, `qty`,
`value`, `doc_type`, `doc_ref`.

#### `stg_inventory_opening` — tồn đầu của một mặt hàng trong một kho

`warehouse_id` (bắt buộc), `item_id` (bắt buộc), `as_of_date`, `qty` (bắt buộc), `value`;
unique theo `(warehouse_id, item_id)`.

#### `stg_inventory_balance` — tồn cuối ngày **như nguồn khai**

`warehouse_id`, `item_id`, `as_of_date` (cả ba bắt buộc, unique), `qty` (bắt buộc), `value`. Là
số dư nguồn *báo cáo*, không dẫn xuất ở đây; nguồn khai số dư mỗi cuối tháng thì không cần tồn
đầu lẫn giao dịch.

---

## 4. Schema `core` — lớp cuối, grain cố định

Mọi bảng `materialized: table`, rebuild toàn bộ mỗi lần, grant `select` cho `cube_reader` sau mỗi
build. Một bảng chỉ tồn tại khi `provided(...)` / `derives(...)` của nguồn cho phép.

### 4.1 Dimension (7)

#### `dim_date` — một ngày lịch

Từ `history_start` tới hai năm sau hôm nay. Luôn build.

| Cột | Mục đích |
|---|---|
| `date_day` (khoá) | |
| `year`, `quarter`, `month`, `month_start`, `month_end`, `is_month_end` | lịch dương; `is_month_end` là thứ các snapshot đứng lên |
| `day_of_week`, `week_start` | dịch theo `week_start_dow` |
| `fiscal_year`, `fiscal_period`, `fiscal_quarter` | theo `fiscal_year_start_month`; năm tài chính gọi theo năm nó kết thúc |
| `is_past_or_today` | |

#### `dim_branch` — một đơn vị có dữ liệu

Luôn build: đọc `branch_id` distinct từ `stg_gl_entry` ∪ `stg_invoice_line` (∪ `stg_cash_movement`
nếu có). Một đơn vị được liệt kê **đúng khi nó có dữ liệu**, không bao giờ vì seed nói nó tồn tại.

| Cột | Mục đích |
|---|---|
| `branch_id` (khoá) | |
| `branch_name` | `cfg_code_label` với `field = 'branch_id'`, hoặc chính mã nếu không có nhãn |

#### `dim_customer` — một đối tác

| Cột | Tính từ |
|---|---|
| `customer_id` (khoá), `customer_name`, `tax_code`, `customer_group_code` | staging |
| `segment`, `segment_label` | `cfg_customer_segment`, prefix dài nhất thắng; `export` / `domestic` / `internal` / `other` |
| `customer_type_code` + `customer_type_label`, `channel_code` + `channel_label`, `region_code` + `region_label`, `suspended_code` + `suspended_label` | mã từ staging, nhãn từ `cfg_code_label` |
| `payment_terms_days` | staging |

#### `dim_supplier` — `supplier_id` (khoá), `supplier_name`, `tax_code`, `supplier_group_code`, `is_active`, `payment_terms_days`

#### `dim_item` — `item_id` (khoá), `item_name`, `item_group_code`, `uom`, `is_active`

#### `dim_warehouse` — `warehouse_id` (khoá), `warehouse_name`, `branch_id`

#### `dim_account` — một tài khoản, đã phân loại

`account_code` (khoá), `account_name`, `parent_code`, `is_active`, **`account_role`** từ
`cfg_account_map`. Tài khoản không prefix nào phủ giữ role null — vẫn được liệt kê, để một dòng sổ
cái trên nó *nhìn thấy được* thay vì lặng lẽ nằm ngoài mọi tổng.

### 4.2 Fact — sổ cái và kết quả kinh doanh

#### `fact_gl_entry` — một dòng bút toán, với vai trò của tài khoản

Fact ledger-first: P&L và mọi thứ là tổng theo tài khoản đọc từ đây qua role, không qua số tài
khoản viết cứng trong báo cáo. `enabled = provided('gl_entry')`.

| Cột | Tính từ / mục đích |
|---|---|
| `gl_line_id` (khoá), `journal_id`, `line_no`, `posting_date`, `account_code` | staging |
| `account_role` | `cfg_account_map`; null nếu không prefix nào khớp |
| `debit_amount`, `credit_amount` | như sổ cái |
| `signed_amount` | `debit − credit`. Doanh thu có số dư có → âm ở đây; đảo dấu là việc của Cube, nơi biết role đang cộng |
| `partner_id`, `branch_id`, `doc_type`, `doc_ref`, `currency`, `fx_rate`, `memo` | staging |
| `item_id`, `warehouse_id`, `qty` | staging — đọc bởi dẫn xuất tồn kho và mua hàng |
| **`is_closing`** | bút toán **kết chuyển**: chạm tài khoản `closing`, hoặc *mọi* dòng đều trên tài khoản P&L. Cộng ngây thơ một tháng đã khoá thì doanh thu bằng 0 và giảm trừ đếm đôi; mọi measure P&L trong Cube loại `is_closing` |

#### `fact_sales_line` — một dòng hoá đơn bán, **luôn luôn**

`enabled` vô điều kiện (invoice_line là bắt buộc). Chỉ giữ dòng có `cfg_status_map.is_revenue`.

| Cột | Tính từ / mục đích |
|---|---|
| `invoice_line_id` (khoá), `invoice_id`, `doc_type`, `line_no`, `customer_id`, `branch_id`, `item_id`, `item_name`, `warehouse_id` | staging |
| `doc_date` | ngày chứng từ |
| `revenue_date` | = `doc_date` — nguồn không có ngày giao, nên đây là ngày duy nhất ghi nhận được |
| `posting_state` | = `status_raw` (`C` đã ghi sổ / `K` chưa) — giữ làm dimension để người đọc thấy mình đang nhìn gì; K có thể mang tỷ giá tạm |
| `currency`, `fx_rate`, `qty`, `uom` | staging |
| **`net_amount`** | tổng `amount` của các slot mà tài khoản **có** khớp role `revenue`; đã là VND, không nhân tỷ giá lại |
| `net_amount_orig` | cùng cách, tiền nguyên tệ |
| **`cogs_amount`** | tổng `amount` của các slot mà tài khoản **nợ** khớp role `cogs`; **null, không bao giờ 0** — dòng chưa có giá vốn mà ghi 0 sẽ đọc là biên 100% |
| `vat_amount` | staging |

#### `fact_target` — một chỉ tiêu kế hoạch

`period_start` (đầu tháng), `branch_id`, `metric`, `target_value`. Thẳng từ `cfg_target`; rỗng
thì giao diện không hiện attainment, không hiện 0%.

### 4.3 Fact — đơn hàng và mua hàng

#### `fact_sales_order_line` — một dòng đơn hàng, với phần còn mở

Chỉ dòng có `cfg_document_status(sales_order).is_counted`.

| Cột | Tính từ |
|---|---|
| `order_line_id` (khoá), `order_id`, `line_no`, `order_date`, `promised_date`, `customer_id`, `branch_id`, `item_id`, `qty_ordered`, `qty_delivered`, `unit_price`, `line_amount`, `line_amount_orig`, `currency`, `fx_rate`, `status_raw` | staging |
| `qty_open` | `qty_ordered − qty_delivered` (giữ dấu, để thấy giao vượt) |
| `is_open` | `qty_open > 0` |
| `open_amount` | `line_amount × max(qty_open, 0) / qty_ordered` — tiền không âm, để backlog không bị giảm bởi phần vượt của dòng khác |
| `is_late` | `promised_date < hôm nay` và còn mở |

#### `fact_purchase_line` — một dòng hoá đơn mua

Từ `purchase_line` (lọc `cfg_document_status(purchase_invoice)`), **hoặc** dẫn xuất từ sổ cái
(`derives: purchases`): mỗi dòng **nợ** của một bút toán **có** tài khoản `payable`, hàng lẫn dịch vụ,
VAT của bút toán rải theo tỷ lệ tiền.

Cột: `purchase_line_id`, `invoice_id`, `line_no`, `doc_date`, `supplier_id`, `branch_id`,
`warehouse_id`, `item_id`, `qty`, `uom`, `net_amount`, `net_amount_orig`, `vat_amount`,
`currency`, `fx_rate`, `status_raw`. Khi dẫn xuất: `purchase_line_id = gl_line_id`,
`invoice_id = journal_id`, `uom` và `net_amount_orig` null, `status_raw = 'posted'`.

### 4.4 Fact — tiền

#### `fact_cash_movement` — một vế thu / chi trên tài khoản **giữ tiền**, có dấu

Giữ các vế của `stg_cash_movement` mà `cash_account_code` khớp role `cash` / `bank`.

| Cột | Tính từ / mục đích |
|---|---|
| `cash_movement_id` (khoá), `movement_date`, `cash_account_code`, `direction`, `partner_id`, `branch_id`, `doc_type`, `doc_ref`, `currency`, `fx_rate`, `memo`, `counterpart_account_code` | staging |
| `cash_account_role` | `cash` hoặc `bank` |
| `signed_amount`, `signed_amount_orig` | `in` dương, `out` âm |
| **`counterpart_role`** | role của tài khoản vế kia: `receivable` = khách trả, `payable` = trả NCC, `cash`/`bank` = chuyển két; null khi map chưa có role — là hàng để map thêm, không phải hàng để bỏ |
| **`is_transfer`** | `counterpart_role in (cash, bank)` — cả hai vế là tiền của công ty |

#### `fact_cash_balance` — một tài khoản tiền tại **mỗi cuối tháng và hôm nay** (snapshot)

`enabled = provided('cash_movement', 'cash_opening')`. Dẫn xuất: số dư đầu kỳ mới nhất nguồn khai +
mọi movement sau đó. Tài khoản có movement mà không có số dư đầu → bắt đầu từ 0 ngày trước
movement đầu tiên.

| Cột | Mục đích |
|---|---|
| `snapshot_date` | cuối tháng, hoặc hôm nay; unique với `(cash_account_code, branch_id)` |
| `is_current` | true trên đúng một snapshot hôm nay |
| `cash_account_code`, `branch_id` | |
| `balance` | `assert_cash_balance_not_negative` từ chối bất kỳ giá trị âm |

### 4.5 Fact — công nợ (phải thu; phải trả là gương với `ap_`, `supplier_id`)

#### `fact_ar_document` — một chứng từ phải thu, số mở và tuổi nợ **tại lúc build**

`enabled = provided('ar_document') or (derives('receivables') and provided('gl_entry', 'ar_opening'))`.

| Cột | Tính từ / mục đích |
|---|---|
| `ar_document_id` (khoá) | từ nguồn; khi dẫn xuất: `ar:<journal_id>:<branch>:<partner>`, `ar:opening:…`, `ar:unapplied:…` |
| `doc_type` | `invoice` / `credit_memo` từ sổ nguồn; khi dẫn xuất: mã chứng từ của sổ cái, cộng `opening` (số mang sang) và `unapplied_credit` (trả vượt mọi chứng từ — tổng 0, mở âm) |
| `doc_no`, `doc_date`, `customer_id`, `branch_id`, `currency`, `fx_rate`, `total_amount`, `total_amount_orig`, `status_raw` | |
| `due_date` | từ nguồn; khi dẫn xuất: `doc_date + payment_terms_days` của khách; `opening` đến hạn ngay ngày mở vì tuổi trước đó không biết; `unapplied_credit` null |
| `paid_amount`, `last_settled_at` | tổng và ngày cuối của các settlement |
| `open_amount` | `total − paid`; **tổng theo khách được `assert_ar_open_matches_ledger` giữ bằng sổ cái đến từng đồng** |
| `is_open` | `open_amount ≠ 0` |
| `days_past_due` | `hôm nay − due_date` |
| `aging_bucket`, `aging_label` | `cfg_aging_bucket`; **chỉ khi còn mở** — chứng từ đã tất toán không có bucket, nên tổng theo bucket là tổng tiền mở |

#### `fact_ar_settlement` — một lần thanh toán của một chứng từ

Từ allocation của nguồn, hoặc dẫn xuất từ sổ cái: mỗi vế **có** trên tài khoản phải thu là một
lần giảm, áp vào chứng từ của đối tác **cũ nhất trước**.

`ar_settlement_id` (khoá), `ar_document_id`, `branch_id`, `customer_id`, `settled_at`, `amount`,
`settled_by_type`, `settled_by_ref` (loại và số chứng từ sổ cái đã trả — null khi từ sổ nguồn).

#### `fact_ar_aging_snapshot` — một chứng từ tại **mỗi cuối tháng** nó còn mở (snapshot)

`snapshot_date`, `ar_document_id` (unique theo cặp), `doc_type`, `doc_date`, `due_date`,
`customer_id`, `branch_id`, `currency`, `total_amount`, `open_amount` (tại mốc đó),
`days_past_due` (`snapshot_date − due_date`), `aging_bucket`, `aging_label`. Số dư cuối tháng
trước là một hàng, không phải tính ngược từ hôm nay.

### 4.6 Fact — tồn kho

#### `fact_inventory_movement` — một giao dịch kho, có dấu theo hướng của kho

Từ `inventory_movement` + `warehouse`, **hoặc** dẫn xuất từ sổ cái (`derives: stock`): các dòng
role `inventory` có `item_id`, `value = debit − credit`.

`inventory_movement_id` (khoá), `movement_date`, `warehouse_id`, `branch_id` (qua
`dim_warehouse`), `item_id`, `movement_type`, `qty`, `value`, `doc_type`, `doc_ref`.

#### `fact_inventory_balance` — một mặt hàng trong một kho tại mỗi cuối tháng (snapshot)

Ưu tiên **số nguồn khai** (`inventory_balance`); nếu không có thì `int_inventory_balance_derived`
(tồn đầu + movement, thêm snapshot hôm nay). Khi cả hai có, `assert_inventory_balance_matches_derived`
giữ dẫn xuất khớp khai báo.

| Cột | Mục đích |
|---|---|
| `snapshot_date`, `warehouse_id`, `item_id` | unique theo bộ ba |
| `is_current` | snapshot mới nhất (khai) / hôm nay (dẫn xuất) |
| `branch_id` | qua `dim_warehouse` |
| `qty`, `value` | hàng có cả hai bằng 0 bị bỏ |
| `last_movement_date` | chỉ khi dẫn xuất; null khi nguồn khai |

`int_inventory_balance_derived` là model trung gian cùng cột, không có cube.

---

## 5. Bảng nào tồn tại trên nguồn nào

Với hai fixture, từ `vars.provides` / `vars.derives` trong `dbt_project.yml`:

| Core | `fixture` | `fixture_ledger` |
|---|:-:|:-:|
| `dim_date`, `dim_branch`, `dim_customer`, `dim_account`, `fact_gl_entry`, `fact_sales_line`, `fact_cash_movement`, `fact_target` | ✓ | ✓ |
| `dim_item` | ✓ | — |
| `dim_supplier`, `dim_warehouse` | ✓ | ✓ |
| `fact_sales_order_line` | ✓ | — |
| `fact_purchase_line` | ✓ | ✓ (sổ cái) |
| `fact_ar_*`, `fact_ap_*` | ✓ (sổ nguồn) | ✓ (sổ cái) |
| `fact_cash_balance` | ✓ | — |
| `fact_inventory_movement` | ✓ | ✓ (sổ cái) |
| `fact_inventory_balance` | ✓ (khai) | ✓ (khai) |

Một ô "—" là **bảng không tồn tại**, không phải bảng rỗng; cube tương ứng vắng và tile vắng.

---

## 6. Các test giữ con số (`dbt/tests/`)

| Test | Giữ gì |
|---|---|
| `assert_core_reconciles_to_staging` | tiền tính lại từ staging theo hình khác lệch không quá một đồng — bắt prefix chồng trong `cfg_account_map` |
| `assert_sales_reconciles_to_ledger` | dòng bán đã ghi sổ khớp sổ cái theo tháng, đơn vị |
| `assert_gl_journal_balances` | mỗi `journal_id` nợ = có |
| `assert_ar_open_matches_ledger`, `assert_ap_open_matches_ledger` | tổng mở theo đối tác = số dư sổ cái |
| `assert_ar_paid_matches_settlements`, `assert_ap_paid_matches_settlements` | `paid_amount` = tổng settlement |
| `assert_cash_balance_not_negative` | không tài khoản tiền nào âm tại bất kỳ snapshot |
| `assert_inventory_balance_matches_derived` | số khai = số dẫn xuất khi cả hai có |
| `assert_aging_buckets_contiguous` | bucket tuổi nợ không hở, không chồng |
| `assert_every_sale_has_segment` | mọi dòng bán có khách thuộc một segment |
| `assert_return_references_resolve` | hàng trả về trỏ tới dòng bán tồn tại |
| `assert_core_not_empty`, `assert_core_revenue_is_not_zero` | bảng được build thì có hàng, và có doanh thu |
