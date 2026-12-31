# Thiết kế kỹ thuật — Lớp báo cáo phân tích trên nền dữ liệu ERP

**Phiên bản:** 1.0
**Ngày:** 10/09/2026
**Loại tài liệu:** Thiết kế kỹ thuật

---

## 1. Phạm vi

### 1.1 Bài toán

Xây dựng một lớp đọc — phân tích đặt trên dữ liệu của các hệ ERP bên ngoài. Hệ thống kéo dữ liệu qua API hoặc kết nối trực tiếp, chuẩn hóa thành một mô hình dữ liệu cố định, và phục vụ truy vấn phân tích qua một lớp ngữ nghĩa.

Kiến trúc phải hỗ trợ **nhiều triển khai độc lập** trên cùng một mã nguồn: mỗi triển khai có cơ sở dữ liệu riêng, máy chủ riêng, và khác nhau ở lớp cấu hình chứ không ở mã nguồn.

**Định hướng từ 16/09/2026 — sản phẩm là CEO Cockpit, mô hình là cố định, nguồn phải vừa khuôn.** Thứ dự án dựng và giữ là bộ `core` + Cube phục vụ một bảng điều hành cấp CEO: mười ba fact, sáu chiều, mười ba cube, và hợp đồng staging nuôi chúng (§4.3, `docs/core-model.md`, `dbt/fixtures/fixture/` là bản chạy được). Hợp đồng staging là **cấu hình của dự án**; mọi hệ nguồn phải được đưa về đúng nó, không có chiều ngược lại — không sửa `core` hay cube cho một nguồn. Nguồn nào cung cấp bản ghi đã đúng hình thì chỉ cần khai báo (§4.5, đường sinh mã); nguồn nào không thì có một lớp thích nghi viết tay, và lớp đó nằm **trong dbt staging, trên raw bất biến** — không bao giờ trong collector Go, vì lý do ở nguyên tắc 1: mapping sai thì sửa SQL và dựng lại, không phải quét lại một nguồn không có lịch sử. Một nguồn được nhận vào dự án khi nó cung cấp được tập thực thể lõi ở §1.2; phần còn lại thiếu thì tile vắng, không phải bảng rỗng (§4.3).

Hệ quả cho cách làm việc: cockpit định nghĩa **ngược xuống** — tile → fact → thực thể staging — chứ không phải nguồn định nghĩa ngược lên. Một thực thể mới chỉ vào hợp đồng khi có một tile cần nó.

### 1.2 Miền dữ liệu

Các miền một cockpit CEO đọc, thực thể staging mà một nguồn phải cung cấp cho mỗi miền, và fact dựng từ đó. Cột **Bắt buộc** là cổng nhận nguồn (§9.3): nguồn không cung cấp đủ các thực thể bắt buộc thì không được nhận vào dự án; thực thể tùy chọn thiếu thì fact và tile tương ứng vắng.

| Miền | Thực thể staging | Fact | Bắt buộc |
|---|---|---|---|
| Kết quả kinh doanh (P&L) | `gl_entry`, `account` | `fact_gl_entry` | **Có** |
| Bán hàng | `invoice_line`, `customer`, `item` | `fact_sales_line` | **Có** (`item` tùy chọn) |
| Tiền | `cash_movement`; `cash_opening` cho số dư | `fact_cash_movement`, `fact_cash_balance` | **Có** (`cash_opening` tùy chọn) |
| Phải thu | `ar_document` + `ar_settlement`; **hoặc** `gl_entry` + `ar_opening` khi nguồn không có sổ công nợ (§4.3) | `fact_ar_document`, `fact_ar_settlement`, `fact_ar_aging_snapshot` | **Có** — một trong hai cách |
| Phải trả | `ap_document` + `ap_settlement`, hoặc `gl_entry` + `ap_opening`; `supplier` | `fact_ap_document`, `fact_ap_settlement`, `fact_ap_aging_snapshot` | Không |
| Đơn hàng | `sales_order_line` | `fact_sales_order_line` | Không |
| Mua hàng | `purchase_line`, `supplier` | `fact_purchase_line` | Không |
| Tồn kho | `inventory_movement`, `inventory_opening`, `warehouse` | `fact_inventory_movement`, `fact_inventory_balance` | Không |
| Kế hoạch | seed `cfg_target`, không phải nguồn | `fact_target` | Luôn có |

Tập bắt buộc — `gl_entry`, `account`, `invoice_line`, `customer`, `cash_movement`, và phải thu (`ar_document`, hoặc `gl_entry` + `ar_opening`) — là phần cockpit không thể thiếu: lợi nhuận, doanh thu, dòng tiền, công nợ phải thu. Danh sách thực thể là hợp đồng staging ở `docs/core-model.md`; bảng này chỉ nói thực thể nào là điều kiện nhận nguồn.

### 1.3 Yêu cầu phi chức năng

| Mã | Yêu cầu | Cách đo |
|---|---|---|
| NFR-1 | Số liệu tầng `core` khớp với dữ liệu nguồn trong ngưỡng sai số 1 đơn vị tiền tệ | Test đối chiếu trong `dbt build` (§4.6) |
| NFR-2 | Truy vấn dashboard trả kết quả dưới 3 giây với 3 năm dữ liệu | Mọi truy vấn trúng pre-aggregation (§5.7) |
| NFR-3 | Độ trễ dữ liệu tối đa 1 giờ | `refresh_key` của pre-aggregation + lịch ETL |
| NFR-4 | Thêm một hệ nguồn mới không sửa file đã có trong `internal/` | Kiểm bằng `git diff` (§9.3) |
| NFR-5 | Phân quyền theo phạm vi dữ liệu phải fail-closed trên mọi đường truy cập | `xdos rls verify` (§5.6) |
| NFR-6 | Mọi trạng thái hệ thống tái tạo được từ `raw.records` | Nguyên tắc 1 (§2.1) |

### 1.4 Ngoài phạm vi

- Ghi ngược dữ liệu về hệ nguồn — hệ thống chỉ đọc.
- Dự báo, mô hình học máy.
- Streaming hoặc độ trễ dưới một phút.
- Ứng dụng di động gốc.

---

## 2. Kiến trúc

### 2.1 Sơ đồ

```
┌─────────────┐
│  Hệ nguồn   │  REST / SOAP / SQL replica / SFTP
└──────┬──────┘
       │ kéo theo lịch
       ▼
┌──────────────────────────────────────────────────────────┐
│  xdos etl        (binary Go, cron gọi)                   │
│  - payload passthrough, không parse                      │
│  - watermark, idempotent, nhật ký chạy                   │
└──────┬───────────────────────────────────────────────────┘
       │ ghi nguyên trạng
       ▼
┌──────────────────────────────────────────────────────────┐
│  PostgreSQL                                              │
│                                                          │
│  raw.records (JSONB)   ← bất biến, chỉ ghi thêm          │
│       │                                                  │
│       │ dbt (container ephemeral, cron gọi)              │
│       ▼                                                  │
│  stg.*   ← chuẩn hóa kỹ thuật, một dòng một thực thể     │
│       ▼                                                  │
│  core.*  ← mô hình chuẩn: dim_*, fact_*  (tầng cuối)     │
│                                                          │
│  cfg_*   ← seed CSV theo triển khai                      │
└──────┬───────────────────────────────────────────────────┘
       │ SQL, bằng role cube_reader (§5.6)
       ▼
┌──────────────────────────────────────────────────────────┐
│  Cube Core       lớp ngữ nghĩa — ĐIỂM CHẶN cho đường này │
│  - measure/dimension định nghĩa một lần                  │
│  - queryRewrite lọc theo phạm vi từ JWT                  │
│  - pre-aggregation → Cube Store                          │
│  - không publish cổng ra host                            │
└──────┬───────────────────────────────────────────────────┘
       │ REST /cubejs-api/v1/load
       │                        ┌──────────────────────────┐
       │                        │ xdos serve               │
       │◄── JWT đã ký ──────────│ - xác thực người dùng    │
       │                        │ - ký securityContext     │
       │                        │ - /api/meta              │
       │                        └──────────────────────────┘
       ▼
┌──────────────────────────────────────────────────────────┐
│  Caddy           TLS tự động, một origin duy nhất        │
│  /cubejs-api/*  → reverse_proxy cube                     │
│  /api/*         → reverse_proxy xdos                     │
│  /*             → file_server web/dist                   │
└──────────────────────────────────────────────────────────┘
                    ▲
                    │  repo riêng: xdos-web (React)

  Đường thứ hai, KHÔNG qua Cube:
  công cụ BI / psql / script  ──► PostgreSQL, bằng role app_reader
                                  (RLS fail-closed, §5.6)
```

### 2.2 Nguyên tắc thiết kế

**Nguyên tắc 1 — Dữ liệu thô là bất biến.**
`raw.records` chỉ ghi thêm, không bao giờ sửa nội dung payload. Đây là trạng thái duy nhất không tái tạo được nếu hệ nguồn xóa lịch sử. Mọi lỗi ở tầng trên đều sửa được bằng cách chạy lại từ raw.

Hệ quả: **ETL không được phép hiểu payload** — không parse, không map, không làm sạch. Việc đó thuộc về dbt.

*Ngoại lệ duy nhất:* cột `fetched_at` được cập nhật khi nguồn khẳng định lại cùng một payload (§3.5). Nội dung payload vẫn bất biến.

**Nguyên tắc 2 — Khác biệt giữa các triển khai nằm ở dữ liệu cấu hình, không nằm trong mã nguồn.**
Một repo, một bộ image. Khác biệt nằm ở `.env`, `source.yml` và các file `cfg_*.csv`.
Từ 23/09/2026, `source.yml` có thêm một chỗ ở: cơ sở dữ liệu của chính triển khai đó,
sửa được từ console (§3.4, khối "Cấu hình nằm trong cơ sở dữ liệu"). Nguyên tắc không đổi
— khác biệt vẫn là dữ liệu cấu hình — chỉ khác ở chỗ dữ liệu đó không còn bắt buộc
đi qua một lần phát hành.

**Nguyên tắc 3 — Một định nghĩa chỉ số dùng chung.**
Mỗi measure được định nghĩa đúng một lần, trong Cube schema. Mọi client đọc cùng định nghĩa đó.

**Nguyên tắc 4 — Grain cố định, quy tắc thay đổi.**
`fact_sales_line` luôn là một dòng hàng trên một chứng từ, ở mọi triển khai. Cái thay đổi là quy tắc áp lên nó (trạng thái nào tính doanh thu, ngày nào ghi nhận), và quy tắc nằm trong `cfg_*`.

**Nguyên tắc 5 — Một triển khai một stack.**
Cơ sở dữ liệu riêng, máy chủ riêng. Phần mã tự viết nằm trong một binary Go duy nhất; phần còn lại là thành phần dựng sẵn chạy nguyên bản, không sửa mã.

**Nguyên tắc 6 — Mặc định phải fail-closed.**
Thiếu cấu hình, thiếu biến, thiếu dòng seed thì hệ thống phải **dừng hoặc trả rỗng có báo động**, không được âm thầm trả nhiều hơn phạm vi cho phép.

**Nguyên tắc 7 — Mỗi đường truy cập có đúng một điểm chặn, và phải nói rõ đường nào chặn ở đâu.**
Hai điểm chặn ở §5.6 phục vụ **hai tập role khác nhau**, không chồng lên nhau bảo vệ. Một role không bao giờ được thuộc cả hai — vì policy trong Postgres hợp lại bằng OR, nên thuộc cả hai nghĩa là cái lỏng hơn thắng.

---

## 3. Lớp thu thập (Go)

### 3.1 Lựa chọn ngôn ngữ

| Lý do | Cụ thể |
|---|---|
| Một artifact | Binary tĩnh ~20MB, image `scratch`. Không runtime phụ thuộc, không lệch phiên bản giữa các triển khai. |
| ETL và dịch vụ xác thực dùng chung | Cùng pool `pgx`, cùng struct config, cùng logic đọc `.env`. Hai subcommand, một lần deploy. |
| Thư viện chuẩn phủ gần hết | HTTP, JSON, hash, router, log đều có sẵn. |

### 3.2 Dependency

`github.com/jackc/pgx/v5`, và `golang.org/x/time/rate` khi nguồn có giới hạn tần suất.

| Việc | Dùng | Cố tình không dùng |
|---|---|---|
| HTTP client | `net/http` + retry tự viết | resty, go-retryablehttp |
| Giới hạn tần suất | `golang.org/x/time/rate` | — |
| Router | `http.ServeMux` (Go 1.22+) | chi, gin, echo |
| JSON | `encoding/json` | — |
| Postgres | `pgx/v5` (JSONB native, `pgx.Batch`) | GORM, sqlx, ent |
| Đọc SQL Server trực tiếp (18/09/2026) | `microsoft/go-mssqldb` — pure Go, binary vẫn tĩnh; chỉ import gói gốc, kéo theo `golang-sql/civil`, `golang-sql/sqlexp`, `google/uuid`, `shopspring/decimal`, `x/crypto` (md4 cho NTLM); các gói Azure và Kerberos bên cạnh không được import | `denisenkom/go-mssqldb` (tiền thân, không còn bảo trì), ODBC (cgo, mất binary tĩnh) |
| Config | `os.Getenv` | viper |
| Đọc `source.yml` | `go.yaml.in/yaml/v3` | `gopkg.in/yaml.v3` (upstream đã archive), `goccy/go-yaml`, đổi cấu hình sang JSON |
| Log | `log/slog` | zap, zerolog |
| Migration lược đồ | `schema.sql` chạy lúc khởi động | golang-migrate, goose |
| Lịch chạy | cron của hệ điều hành gọi `xdos etl` | ticker trong process |

Chọn cron thay vì ticker trong process vì cron thất bại thì có exit code quan sát được; một goroutine chết thì im lặng.

Dòng YAML là dependency thứ ba, và nó được thêm vào đúng lúc có thứ cần đọc: `source.yml`. Nó là **trình đọc định dạng**, không mang hành vi lúc chạy — đó là chỗ khác nhau với viper, thứ bị loại vì kéo theo cả một khung cấu hình. Chọn `go.yaml.in/yaml/v3` vì `gopkg.in/yaml.v3` đã bị archive ở thượng nguồn: cùng mã, cùng API, nhưng còn người bảo trì. `goccy/go-yaml` bị loại vì bề mặt tính năng rộng hơn nhiều so với thứ dự án này cần. Đổi cấu hình sang JSON thì không cần dependency nào, nhưng JSON không có comment — mà đây là file người vận hành sửa tay và là nơi ghi hiểu biết riêng của từng triển khai.

### 3.3 Hợp đồng nguồn dữ liệu

#### Ranh giới trừu tượng hóa

Các hệ ERP cần tích hợp không đồng nhất về giao thức: REST/JSON, SOAP/XML, đọc trực tiếp read-replica SQL Server, hoặc file thả lên SFTP. **Interface không được có hình dạng HTTP** — nếu có, nó vỡ ở nguồn thứ hai.

Ranh giới đúng: *"cho tôi bản ghi của thực thể này, tiếp từ chỗ này"*. Mọi thứ về giao thức, xác thực, phân trang nằm bên trong implementation.

```go
package source

// Source là hợp đồng duy nhất giữa khung ETL và một hệ nguồn.
// Implement được bằng REST, SOAP, SQL trực tiếp, hay đọc file.
type Source interface {
	Name() string                 // ghi vào raw.records.source
	Entities() []Entity           // các thực thể logic nguồn này cấp được
	Fetch(context.Context, FetchRequest) (FetchPage, error)
}

type FetchRequest struct {
	Entity Entity
	Cursor string    // rỗng = kéo từ đầu. Nội dung do source tự định nghĩa.
	Since  time.Time // gợi ý; source được phép bỏ qua nếu nguồn không lọc được
}

type FetchPage struct {
	Records []Record
	Cursor  string // rỗng = hết dữ liệu
}

type Record struct {
	ExternalID string          // khóa ổn định trong hệ nguồn
	Payload    json.RawMessage // nguyên trạng, không parse
}
```

Source cần dọn tài nguyên (pool SQL, phiên SFTP) thì implement thêm `io.Closer`; khung kiểm tra bằng type assertion. Không đưa `Close()` vào interface chính để source REST không phải viết method rỗng.

#### Ba quyết định làm nên hợp đồng này

**1. `Cursor` là chuỗi mờ.** Khung không bao giờ đọc nội dung, chỉ cất vào `raw.sync_state.last_cursor` và trả lại nguyên vẹn ở lần chạy sau.

| Kiểu phân trang | `Cursor` chứa gì |
|---|---|
| Cursor/token của API | token nguyên bản |
| Số trang | `"page=7"` |
| Offset/limit | `"offset=3500"` |
| Keyset trên SQL | `"2026-08-31T10:00:00Z\|INV-44821"` |
| Danh sách file SFTP | tên file cuối đã xử lý |

Nếu khung mà hiểu cursor, nó phải biết trước tất cả các kiểu — và sẽ thiếu đúng cái kiểu mà nguồn tiếp theo dùng.

**2. `Entity` là từ vựng logic dùng chung, không phải tên bảng của hệ nguồn.** Đây là phần chịu lực thật của trừu tượng hóa; interface Go chỉ là vỏ.

```go
const (
	Invoice   Entity = "invoice"    // dòng hàng nằm trong payload, xem §4.3
	Customer  Entity = "customer"
	Item      Entity = "item"
	Inventory Entity = "inventory"
	Purchase  Entity = "purchase"
)
```

Việc ánh xạ tên thực thể của từng hệ nguồn nằm trong implementation của nó. dbt chỉ biết từ vựng logic.

**`invoice_line` không phải một entity.** Dòng hàng được bung từ payload hóa đơn ở tầng dbt (§4.3); lưu thành entity riêng làm dòng hàng bị xóa tồn tại vĩnh viễn trong raw. Nếu gặp hệ nguồn mà dòng hàng thật sự là endpoint riêng, thêm lại `InvoiceLine` khi đó — kèm xử lý tombstone (ghi chú cuối §4.3).

**3. Source không chuẩn hóa payload.** `Entity` chỉ hứa "đây là hóa đơn theo cách hiểu của hệ nguồn này", không hứa hình dạng.

#### Đăng ký nguồn

```go
// internal/source/registry.go — thêm nguồn mới = một dòng ở đây + một thư mục
var registry = map[string]func() (Source, error){
	"erp_a": func() (Source, error) { return erpa.New(erpa.ConfigFromEnv()) },
	"erp_b": func() (Source, error) { return erpb.New(erpb.ConfigFromEnv()) },
}

func Open(name string) (Source, error) {
	newSrc, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("nguồn không tồn tại: %q", name)
	}
	return newSrc()
}
```

Chọn bằng biến môi trường `SOURCE`. Mỗi source tự đọc biến môi trường của riêng nó trong `ConfigFromEnv` — không có registry cấu hình tập trung, không reflection.

Map tường minh thay vì `init()` + blank import: một lệnh grep ra được toàn bộ nguồn đang có, và thứ tự khởi tạo không phụ thuộc thứ tự import.

#### Phần dùng chung cho nguồn REST

```go
// internal/httpx — source REST giữ một con; source SQL/SFTP không dùng.
type Client struct {
	HTTP    *http.Client
	Limiter *rate.Limiter       // nil = không giới hạn
	Auth    func(*http.Request) // gắn Bearer, API key, chữ ký...
}

func (c *Client) GetJSON(ctx context.Context, url string, out any) error
```

Struct để **nhúng vào**, không phải lớp cơ sở để kế thừa. `Auth` là một hàm chứ không phải interface vì mỗi hệ nguồn ký request một kiểu và không có gì chung để trừu tượng hóa thêm.

#### Test tuân thủ

Một interface không có test tuân thủ chỉ là tài liệu. Mỗi implementation chạy chung một bộ test, dựa trên response thật đã ghi lại trong `testdata/`:

```go
// internal/source/conformance.go
func TestConformance(t *testing.T, s Source) {
	t.Run("external_id ổn định", ...)       // fetch hai lần, cùng ID
	t.Run("cursor tiến về phía trước", ...)  // trang 2 không lặp lại trang 1
	t.Run("cursor rỗng = từ đầu", ...)
	t.Run("trang cuối trả cursor rỗng", ...) // nếu không, khung lặp vô hạn
	t.Run("payload là JSON hợp lệ", ...)
	t.Run("tôn trọng ctx bị hủy", ...)
}
```

Bốn test đầu bắt bốn cách một implementation mới làm hỏng dữ liệu mà không báo lỗi. Test cuối bắt lỗi treo job.

### 3.4 Nguồn khai báo bằng cấu hình

Implementation `Source` mặc định là một trình thông dịch đọc `tenants/<tên>/source.yml`. Đường viết Go ở §3.3 vẫn tồn tại vĩnh viễn làm lối thoát.

> **Điều kiện tiên quyết đã hoàn tất** (§12 mục 2): schema dưới đây được viết lại sau khi đối chiếu với nhiều hệ nguồn khác nhau.
>
> Quy tắc cũ vẫn giữ nguyên: **hiện thực hóa cái mà hệ nguồn thật đang dùng, không hiện thực hóa cả danh sách.** Ba thứ đã biết là có thật nhưng chưa hệ nguồn nào của ta cần — kênh tombstone trong envelope, đọc bằng POST, và mã lỗi nằm trong body HTTP 200 — được ghi lại ở bảng giới hạn phía dưới và cố tình không xây. Một knob không ai vặn là thứ linh hoạt đã chết.

```go
// cmd/xdos — ba đường gặp nhau ở đây
func openSource(ctx context.Context, cfg config.ETL, pool *pgxpool.Pool) (source.Source, error) {
	stored, err := (&console.Configs{Pool: pool}).Current(ctx)   // bản lưu từ console
	if stored == nil && cfg.SourceConfig == "" {
		return source.Open(cfg.SourceName)   // lối thoát: implementation viết tay
	}
	// stored != nil ⇒ decl.Parse(stored.Body); ngược lại decl.Load(cfg.SourceConfig)
	// ... Resolve(bí mật trong DB, rồi os.Getenv), Validate(), kiểm Name == cfg.SourceName
	return decl.Open(declared)
}
```

##### Cấu hình nằm trong cơ sở dữ liệu (23/09/2026)

Quyết định của product owner: **người của chính triển khai — của khách hoặc của đội
triển khai — đổi được thứ mình thu thập mà không cần shell và không cần một lần phát
hành.** Đó là lý do console tồn tại, và nó lật một điều §2.2 nguyên tắc 2 từng ngụ ý:
cấu hình nguồn không còn bắt buộc đi qua git.

Cách đặt:

- `raw.source_config` giữ **mỗi lần lưu là một bản**, nguyên văn YAML kể cả comment —
  comment là chỗ một triển khai ghi lại hiểu biết riêng về hệ nguồn của nó, và một bản
  parse rồi in lại sẽ mất chúng. Collector chạy theo bản mới nhất.
- `tenants/<tên>/source.yml` vẫn là **đường lùi và điểm xuất phát**: triển khai chưa lưu
  gì thì chạy theo tệp, và khung soạn trên console mở ra chính nội dung tệp đó.
- `raw.source_secret` giữ giá trị của những cái tên `${...}`. Ghi từ console, **không bao
  giờ đọc ngược ra giao diện**, và đứng thay cho biến môi trường cùng tên. Giá trị lưu
  nguyên văn, như khoá của trợ lý — **bản backup cơ sở dữ liệu từ nay mang theo credential
  ERP của khách**, đó là cái giá đã biết và đã chấp nhận.

Cái mất, nói thẳng: **code review và bốn cổng CI đọc tệp đó không còn nhìn thấy cấu hình
nữa.** Trả lại bằng ba thứ, và chỉ ba thứ này đứng giữa một cấu hình sai và một bảng
`raw.records` không lấy dòng nào ra được:

1. Một bản lưu phải **parse được, qua `Validate()`, và `name` phải khớp `SOURCE`** — lệch
   tên là lịch sử một hệ nguồn bị chẻ làm hai, và không có gì báo.
2. **Chạy thử**: gọi thật một trang của một thực thể bằng chính cấu hình đang sửa, hiện
   bản ghi trả về, **không ghi gì**. Đây là cách duy nhất biết một path, một tên tham số
   hay một credential sai mà không phải trả giá bằng dữ liệu đã ghi.
3. **Lịch sử**: mỗi lần lưu là một bản, quay lại là lưu lại nội dung bản cũ. Không có
   đường nào xoá thứ đã có.

Một giới hạn có chủ đích: **khối `fields:` sửa trên console chỉ cảnh báo, không có tác
dụng.** Model `stg_*` sinh ra từ nó là tệp trong repo (§4.5); chỉ `xdos dbt gen` cộng một
lần phát hành mới đổi được. Console nói thẳng câu đó thay vì im lặng — đây đúng là kiểu
hỏng §10 gọi tên: đổi một thứ, không có gì báo là nó không có tác dụng.

Phương án bị loại: **giao diện soạn rồi xuất YAML cho người ta commit** (giữ git làm
nguồn sự thật, giữ nguyên code review và CI). Loại vì nó không giải được bài toán đã đặt
ra — khách không có repo, và đội triển khai đổi một khoá API lúc nửa đêm thì vẫn phải
qua một lần phát hành.

Hai điều đáng nói về đoạn này. **Nó nằm ở `cmd/xdos`, không nằm trong `internal/source`** — trình thông dịch dựng trên package đó, nên package đó không với ngược lại được mà không tạo import cycle. Và **triển khai phải nói rõ mình đi đường nào** bằng `XDOS_SOURCE_CONFIG`, không để chương trình đoán: đoán sai thì lần chạy vẫn thu dữ liệu, chỉ là ghi dưới một cái tên khác. Cũng vì vậy mà `name` trong `source.yml` phải khớp `SOURCE`; lệch nhau là lịch sử của một hệ nguồn bị chẻ làm hai, và không có gì báo.

#### Nguồn REST

```yaml
name: erp_a
kind: rest
base_url: ${ERP_A_BASE_URL}

auth:
  kind: header                # bearer | header | basic | oauth2_client_credentials
  header: X-API-KEY           # trường của auth phụ thuộc kind — xem bảng dưới
  value: ${ERP_A_API_KEY}

headers:                      # header cố định KHÔNG phải credential
  Retailer: ${ERP_A_TENANT}

rate_limit: 10/s
timeout: 30s

entities:
  invoice:
    path: /api/v1/sales-invoices
    query:                             # tham số cố định của entity này
      docType: INV
    records_path: data                 # đường vào mảng bản ghi trong envelope
    id_field: id                       # hỗ trợ lồng: "header.docNo"; hoặc danh sách
                                       # [doc, line, slot] khi không trường nào tự đủ định danh
    pagination:
      kind: page                       # cursor | page | offset | none
      page_param: pageIndex
      size_param: pageSize
      first_page: 1                    # 0 hoặc 1, tùy hệ nguồn
      size: 200
      total_pages_path: totalPages     # hoặc total_path, hoặc để trống ⇒ dừng khi trang ngắn
    incremental:                       # nguồn NÓI ĐƯỢC cái gì đã đổi
      param: updatedSince
      format: rfc3339                  # rfc3339 | date | unix | dd-MM-yyyy
```

Hệ nguồn không nói được cái gì đã đổi thì bỏ `incremental` và khai `window`; endpoint danh mục không có bộ lọc thời gian nào thì khai `full: true`. **Đúng một trong ba, luôn luôn tường minh** — bỏ trống cả ba không có nghĩa là "lấy hết", nó có nghĩa là ai đó quên một khối.

**SQL viết tay cũng là dòng trong cơ sở dữ liệu (25/09/2026).** `raw.source_model` giữ `stg_*.sql` và macro của triển khai, mỗi lần lưu một phiên bản, có phiên bản "gỡ"; `xdos dbt prepare` ghi bản đã lưu vào `/generated` **đè** model sinh ra và file cùng tên trong thư mục gắn vào — bản lưu thắng, như rule lưu thắng rule trong thư mục — và thư mục chỉ còn là fallback. Cái giá, chủ sản phẩm chấp nhận: tài khoản `admin` chạy được SQL tuỳ ý trong lần dựng, với quyền của lần dựng, trên cơ sở dữ liệu của chính triển khai đó — trước đây cần shell trên máy chủ; trang console nói rõ điều này phía trên ô soạn. Không có kiểm tra SQL nào trước lần dựng ngoài tên (`stg_<thực thể>` thuộc hợp đồng); lần dựng hỏng thì `build_log` và webhook nói.

**`incremental` bị `xdos source validate` từ chối, có tên và có lý do (25/09/2026).** Khối vẫn được đọc để từ chối đúng chỗ, nhưng không nguồn nào được thu theo nó: §4.3 chỉ giữ lại những gì lần quét hoàn tất gần nhất trả về — đó là cách duy nhất thấy chứng từ bị xóa — nên một lần thu "chỉ những gì đã đổi" trả về đúng những thay đổi, và staging co lại còn chừng ấy dòng; một lần chạy không có gì đổi để staging rỗng. Chưa nguồn nào cần: `window` và `full` đã phủ các hệ từng gặp. Khi có nguồn cần, lớp biến đổi phải có chế độ riêng cho nó trước (giữ phiên bản mới nhất của mọi id qua nhiều lần quét, và một cơ chế riêng cho xóa) rồi mới bỏ lệnh từ chối.

```yaml
    window:                            # nguồn CHỈ lọc được theo ngày chứng từ
      start_param: startTime
      end_param: endTime
      format: dd-MM-yyyy
      chunk: 1month
      not_before: 2026-01-01
```

**`auth` có hình dạng riêng theo từng `kind`:**

| `kind` | Trường | Dùng cho |
|---|---|---|
| `header` | `header`, `value` | Một khóa tĩnh trong một header tự đặt tên |
| `bearer` | `token` | `Authorization: Bearer <token>` |
| `basic` | `username`, `password` | |
| `oauth2_client_credentials` | `token_url`, `client_id`, `client_secret`, `token_path`, `header`, `prefix` | Đổi credential lấy token rồi mới gọi |

`headers` tách khỏi `auth` có chủ đích: một header bắt buộc nhưng không phải credential — mã cửa hàng, mã đơn vị — nếu nhét vào `auth` thì mỗi header mới lại nong rộng schema xác thực thêm một lần.

**Bí mật không nằm trong YAML.** `${...}` được thay lúc nạp; `source.yml` commit vào git được, `.env` thì không. Từ 23/09/2026 giá trị có thể nằm trong cơ sở dữ liệu thay vì biến môi trường (xem ngay dưới), nhưng chỗ khai trong YAML vẫn chỉ là cái tên.

**`window` không phải `incremental` viết cách khác.** Hai khối trông giống nhau và nghĩa ngược nhau. `incremental` nói *"chỉ hỏi những gì đã đổi từ lần trước"*, và nó giả định nguồn trả lời được câu đó. `window` nói *"hỏi cả khoảng ngày chứng từ này, mỗi lần chạy, vì nguồn không nói được cái gì đã đổi"* — cơ chế quét lại ở §3.5.

Gộp hai khối làm một thì một nguồn sẽ khai `incremental` cho một năng lực nó không có, và hỏng kiểu đó im lặng: chứng từ sửa không bao giờ được thu lại, số không sai trông thấy mà chỉ cũ đi. Khai đúng một trong hai là bắt buộc; khai cả hai, hoặc không khai cái nào, đều bị `xdos source validate` từ chối — và `incremental` một mình cũng bị từ chối, vì lý do ở §3.4 trên.

`chunk` không phải knob tối ưu. Có hệ nguồn lưu chứng từ theo bảng tháng và tự `UNION ALL` chúng lại, nên hỏi chín tháng một lần là ghép chín bảng trong một transaction. Chia nhỏ còn giới hạn cái giá của một lần lỗi: mất một tháng phải làm lại, không phải cả kỳ.

#### Nguồn SQL trực tiếp (hiện thực 18/09/2026)

```yaml
name: erp
kind: sql
driver: sqlserver                 # tên driver đã link vào binary; danh sách đóng
dsn: ${ERP_DSN}                 # địa chỉ và credential, luôn là tham chiếu
timeout: 60s
entities:
  ledger.ln:
    sql: |
      select top (@size) * from JDT1
      where TransId > @cursor_1 or (TransId = @cursor_1 and Line_ID > @cursor_2)
      order by TransId, Line_ID
    id_field: [TransId, Line_ID]
    cursor_fields: [TransId, Line_ID]   # keyset: trang sau tiếp từ giá trị các cột này ở dòng cuối
    cursor_start: [0, -1]               # trang đầu: literal dưới mọi giá trị thật
    page_size: 1000
    full: true                          # mỗi lần chạy đọc cả bảng, phải nói ra
```

Câu lệnh là phương ngữ của hệ đó và khung không phân tích nó; khung chỉ **bind** `@size` và `@cursor_1..n` (một tham số một cột cursor, đúng thứ tự) và kiểm ở validate rằng câu lệnh có bind đủ, không bind gì khác, và `cursor_start` dài bằng `cursor_fields`. Mỗi dòng về là một object JSON, cột nào tên nấy, kiểu do driver nói: `decimal`/`money` giữ nguyên chữ số thành số JSON (không qua float), nhị phân thành base64, thời gian thành RFC 3339 — vẫn nguyên tắc 1. **Một bảng một entity**: kết quả có hai cột trùng tên bị từ chối, vì đó là hình dạng của một `join`, và join là việc của staging (`stg_invoice_line` nối `invoice.hd` với `invoice.ln` trên `DocEntry`), không phải của collector. Dòng chứng từ tách bảng được thu như phần định danh của entity (`invoice.hd`, `invoice.ln`) — cơ chế "thu theo phần" đã có — và vì mỗi lần chạy quét cả bảng, dòng biến mất ở nguồn là dòng `fetched_at` không được lần quét thành công cuối cùng chạm tới, đúng như mọi entity khác. `incremental`/`window` chưa hỗ trợ cho `sql`: chưa nguồn nào cần, và quét toàn bộ là đủ và đúng. Cursor mờ là JSON có kiểu (`{"k":[{"n":1},{"n":1}]}`): một mốc thời gian phải quay lại là thời gian, bind dưới dạng chữ thì so sánh theo quy tắc parse của đầu kia. Conformance suite chạy trên một `rowReader` giả đọc hàng ghi lại, không cần server; test tích hợp bật bằng `XDOS_TEST_MSSQL_DSN`.

#### Giới hạn của đường khai báo

| Tình huống | Khai báo được? |
|---|---|
| REST, JSON, bốn kiểu phân trang thông dụng | Có |
| Đọc SQL trực tiếp, keyset | Có — `kind: sql`, SQL Server (18/09/2026); một bảng một entity, join để staging |
| Đổi credential lấy token bằng một request cố định, rồi gọi | Có — `oauth2_client_credentials`. Hai trong ba hệ đã đối chiếu dùng cách này, nên nó là ca thường, không phải ca lạ |
| Header cố định không phải credential | Có — `headers` |
| Lọc theo khoảng ngày chứng từ thay vì theo mốc sửa | Có — `window` |
| SOAP/XML | **Không** — cần implementation Go, hoặc proxy XML→JSON đặt trước |
| Xác thực phải đọc gì đó từ trang trả về, MFA, hoặc ký từng request | **Không** |
| Phân trang phụ thuộc nội dung bản ghi trước | **Không** |
| API trả HTTP 200 kèm mã lỗi trong body | **Không** — nguy hiểm nhất trong bảng: coi 200 là thành công thì body lỗi được lưu thành bản ghi, mà `raw.records` là tầng duy nhất không phục hồi được |
| Đọc bằng POST kèm body | **Không** |
| Kênh tombstone trong envelope (mảng id đã xóa) | **Chưa** — có thật ở một hệ đã đối chiếu, nhưng `raw.records` chưa có chỗ chứa và chưa nguồn nào của ta cần. Xây khi có nguồn cần, không xây trước |

Một hệ thống chỉ có đường khai báo sẽ ép nhét logic vào YAML dưới dạng biểu thức — và YAML có biểu thức thì đã là ngôn ngữ lập trình, chỉ khác là không debug được. Đó là lý do registry ở §3.3 phải tồn tại vĩnh viễn.

#### Validate lúc khởi động

```
xdos source validate --config tenants/<tên>/source.yml
```

Kiểm: mọi `entity` nằm trong từ vựng logic, `records_path`/`next_path` khớp response mẫu trong `testdata/`, `kind` hợp lệ. Chạy trong CI. Sai chính tả một đường dẫn JSON mà chỉ phát hiện lúc job đêm chạy là kịch bản phải chặn.

Bốn kiểm tra nữa là hệ quả trực tiếp của schema ở trên, và cả bốn đều bắt lỗi mà lúc chạy thật sẽ im lặng:

- **Đúng một trong `incremental`, `window` và `full`.** Thiếu cả ba thì mỗi lần chạy kéo về toàn bộ lịch sử mà không ai chủ ý như vậy; khai hai cái thì không đọc được cái nào thắng. `incremental` một mình thì bị từ chối bằng tên, vì lớp biến đổi chưa tiêu thụ được nó.
- **Trường của `auth` khớp với `kind` của nó.** Khai `kind: header` mà quên `header:` thì credential không được gửi đi, và nguồn trả 401 — ồn ào; nhưng khai `kind: bearer` với một `value:` thừa thì trường thừa bị bỏ qua lặng lẽ.
- **`pagination` có đủ tên tham số cho `kind` của nó.** Thiếu `size_param` thì nguồn dùng kích thước mặc định của nó, và một `size: 200` viết trong cấu hình trở thành lời nói dối.
- **`format` nằm trong whitelist.** Sai định dạng ngày thì nguồn hoặc trả 400, hoặc tệ hơn, hiểu sang một ngày khác.

Trình thông dịch cũng là một `Source`, nên nó chạy chung bộ test tuân thủ ở §3.3.

### 3.5 Ghi dữ liệu

```go
b := &pgx.Batch{}
for _, r := range recs {
	h := sha256.Sum256(r.Payload)
	b.Queue(`insert into raw.records
	         (source, entity, external_id, payload, payload_hash)
	         values ($1,$2,$3,$4,$5)
	         on conflict (source, entity, external_id, payload_hash)
	         do update set fetched_at = now()`,
		s.Name(), entity, r.ExternalID, r.Payload, hex.EncodeToString(h[:]))
}
```

**Vì sao `do update` chứ không phải `do nothing`.**

Kịch bản: một chứng từ đi `POSTED` → `DRAFT` → `POSTED`. Ở lần thứ ba, payload trùng hệt lần một nên hash trùng. Với `do nothing`, `raw.records` giữ hai dòng: `POSTED` với `fetched_at` cũ, `DRAFT` với `fetched_at` mới hơn. Phép khử trùng `order by fetched_at desc` ở §4.3 sẽ trả về **`DRAFT`** — chứng từ biến mất khỏi kết quả dù nguồn đang ghi nhận nó.

Với `do update set fetched_at = now()`, ngữ nghĩa của `fetched_at` trở thành **"lần gần nhất nguồn còn khẳng định payload này"** — chính là thứ phép khử trùng cần. Nội dung payload vẫn không bao giờ bị sửa.

Giữ thêm cột `first_seen_at` không bao giờ đụng vào.

**Cái giá:** mỗi lần khẳng định lại là một lần ghi. Với nguồn có mốc sửa, chạy thường ngày theo cursor thì không đáng kể — chỉ bản ghi thật sự đổi mới quay về. Với nguồn không có mốc sửa (xem ngay dưới) thì mọi lần chạy đều viết lại mọi dòng nó chạm tới, sinh bloat và áp lực vacuum — ở đó đây là chi phí thường trực chứ không phải chi phí của `xdos etl --full`.

```
ponytail: chưa đặt fillfactor từ đầu vì nó tốn 10% dung lượng cho một
vấn đề chưa chắc xảy ra. Đặt khi backfill đầu tiên thật sự chậm, hoặc khi
pg_stat_user_tables.n_dead_tup trên raw.records vượt ~20% n_live_tup:

  alter table raw.records set (fillfactor = 90);   -- chừa chỗ cho HOT update

Nếu ingest lần đầu quá chậm → COPY vào temp table rồi insert...select.
NHƯNG phải khử trùng trong temp table trước:

  insert into raw.records (...)
  select distinct on (source, entity, external_id, payload_hash) ...
  from tmp_records
  order by source, entity, external_id, payload_hash, fetched_at desc
  on conflict (source, entity, external_id, payload_hash)
  do update set fetched_at = excluded.fetched_at;

Không có distinct on, Postgres ném:
  "ON CONFLICT DO UPDATE command cannot affect row a second time"
khi lô có hai dòng cùng khóa xung đột. pgx.Batch gửi từng câu lệnh riêng
nên không gặp — lỗi này chỉ xuất hiện đúng lúc chuyển sang COPY để tối ưu.
```

#### Nguồn không có mốc sửa: quét lại cửa sổ

Không phải hệ nguồn nào cũng có trường "sửa lúc nào". Hệ thật đầu tiên không có: nó chỉ lọc được theo **ngày chứng từ**. Với một nguồn như vậy, watermark hiểu theo nghĩa "đã thu tới đâu" là vô nghĩa — một chứng từ sửa hôm nay vẫn mang ngày chứng từ của tháng trước, và một watermark tiến về phía trước sẽ không bao giờ quay lại nhìn nó.

**Quyết định: mỗi lần chạy quét lại toàn bộ kỳ, chia theo tháng.** Watermark ghi *lần quét đầy đủ thành công gần nhất*, không phải mốc cao nhất đã thu.

Phương án bị loại là **cửa sổ lùi N tháng**: rẻ hơn, nhưng một chứng từ sửa ở tháng N+1 sẽ không bao giờ được thu lại và không có cơ chế nào báo. Nó đổi một lỗi ồn ào lấy một lỗi im lặng, và §10 đã đủ dài.

Điều làm phương án này khả thi là quy mô, nên phải nói ra bằng số: hệ thật đầu tiên có khoảng 200 nghìn dòng một năm ở grain dòng chứng từ, tức một lần quét đầy đủ là chừng mười hai loạt request theo tháng cộng phân trang. Khi một triển khai nào đó vượt xa con số đó, cửa sổ lùi mới đáng bàn lại — và bàn lại bằng số đo, không bằng cảm giác.

Chia theo tháng, không hỏi cả kỳ một lần: bảng nguồn phân vùng theo tháng và server tự `UNION ALL` chúng lại, nên một truy vấn chín tháng là chín bảng ghép trong một transaction. Chia nhỏ cũng giữ cho một lần lỗi chỉ mất một tháng phải làm lại.

Hệ quả thứ hai, quan trọng hơn: quét đầy đủ là **điều kiện để phát hiện chứng từ bị xóa**. Nguồn không phát tombstone; thứ duy nhất nói lên một chứng từ đã biến mất là việc nó không xuất hiện trong một lần quét mà ta biết chắc là đầy đủ. Cách `stg` dùng dữ kiện đó nằm ở §4.3.

### 3.6 Lược đồ lưu trữ

```sql
create schema raw;

create table raw.records (
    id            bigserial primary key,
    source        text        not null,
    entity        text        not null,
    external_id   text        not null,
    payload       jsonb       not null,
    payload_hash  text        not null,
    first_seen_at timestamptz not null default now(),   -- không bao giờ cập nhật
    fetched_at    timestamptz not null default now(),   -- lần gần nhất nguồn khẳng định lại
    unique (source, entity, external_id, payload_hash)
);

create index on raw.records (entity, external_id, fetched_at desc);
create index on raw.records (entity, fetched_at);

create table raw.sync_state (
    source           text not null,
    entity           text not null,
    last_cursor      text,
    last_run_at      timestamptz,   -- thời điểm BẮT ĐẦU lần quét hoàn tất gần nhất
    walk_started_at  timestamptz,   -- thời điểm bắt đầu lần quét đang dở; null khi không có
    primary key (source, entity)
);

create table raw.sync_log (
    id           bigserial primary key,
    entity       text not null,
    started_at   timestamptz not null,
    finished_at  timestamptz,
    record_count int,
    status       text,          -- ok | error
    error_text   text
);

create index on raw.sync_log (entity, started_at desc);
```

Ba lựa chọn đáng giải thích:

- **Không có cột phân biệt triển khai.** Mỗi triển khai một cơ sở dữ liệu (§7.1). Một cột không ai đọc chỉ là chỗ cho người sau hiểu nhầm rằng hệ thống multi-tenant trong cùng một database.
- **Không có index GIN trên `payload`.** Không truy vấn nào lọc theo nội dung JSONB; dbt luôn quét theo `entity`. GIN làm ingest chậm rõ rệt và chiếm nhiều dung lượng. Thêm lại khi có truy vấn thật cần nó.
- **Index `(entity, external_id, fetched_at desc)`** phục vụ đúng phép khử trùng ở §4.3. Index này chỉ dùng được vì phép khử trùng dedupe theo `external_id` chứ không theo biểu thức JSONB.

### 3.7 Ba bảo đảm bắt buộc

| Bảo đảm | Cách làm | Vì sao |
|---|---|---|
| Watermark bền vững | Bảng `raw.sync_state`, cập nhật sau khi commit thành công. `last_run_at` là thời điểm **bắt đầu** lần quét hoàn tất gần nhất, không phải kết thúc: bản ghi đổi trong lúc quét có thể đã được đọc trước khi đổi (§3.5) | Job lỗi giữa chừng để lại watermark sai nếu dựa vào `max(fetched_at)` |
| Idempotent | Hash payload + `on conflict ... do update set fetched_at` | Chạy lại hai lần không nhân đôi dữ liệu, và trạng thái quay vòng vẫn đúng |
| Nhật ký chạy | Bảng `raw.sync_log` | Truy nguyên số lượng bản ghi và lỗi của từng lần chạy |

---

## 4. Lớp biến đổi (dbt)

### 4.1 Công cụ

- **dbt-core 1.12.x** + **dbt-postgres 1.10.x**. Không dùng dbt Core 2.0 khi nó còn ở giai đoạn release candidate.
- Gói bổ sung: `dbt_utils`, `dbt_expectations`.

Chưa dùng `elementary` — §8 đã có `sync_log`, `source freshness` và cảnh báo. Thêm khi số lượng test fail đủ nhiều để cần một dashboard riêng cho chúng.

### 4.2 Cấu trúc dự án

```
dbt/
  models/
    staging/
      _sources.yml
      _stg_models.yml
      <source>/           # viết tay
        stg_invoice_line.sql
        stg_item.sql
        generated/        # do `xdos dbt gen` sinh ra, trong thư mục của nguồn
          stg_customer.sql
          stg_account.sql
    core/
      dim_customer.sql
      dim_item.sql
      dim_org.sql
      dim_date.sql
      fact_sales_line.sql
      fact_inventory_snapshot.sql
      fact_purchase_line.sql
  seeds/
    cfg_status_map.csv        # dùng chung: quy tắc nghiệp vụ mọi triển khai đọc
    cfg_metric_rule.csv
    cfg_calendar.csv
    <source>/                 # số liệu một nguồn giao bằng file, không qua API
      ar_opening.csv          #   chỉ dựng cho đúng nguồn đó, như thư mục staging
      ap_opening.csv
  snapshots/
    snap_customer.sql
    snap_item.sql
  macros/
    branch_rls.sql        # macro dùng chung cho post_hook RLS (§5.6)
  tests/
    assert_core_matches_stg_revenue.sql
    assert_core_not_empty.sql
  dbt_project.yml
```

### 4.3 Hai tầng

**`stg` — chuẩn hóa kỹ thuật.** Một dòng một thực thể. Chỉ bóc JSONB ra cột, ép kiểu, chuẩn ngày giờ và tiền tệ, loại bản ghi rác. **Không có logic nghiệp vụ.** Tầng này giống nhau cho mọi triển khai dùng cùng một hệ nguồn.

**`core` — mô hình chuẩn, tầng cuối cùng của dbt.** Dim/fact với grain cố định. Đây là nơi áp quy tắc nghiệp vụ, và quy tắc lấy từ `cfg_*`.

Không có tầng rollup dựng sẵn trong dbt: Cube đọc thẳng `core.*` và tự dựng pre-aggregation (§5.1). Dựng cả hai là trả giá hai lần cho cùng một việc.

#### Model staging — khử trùng theo `external_id`

`raw.records` là append-only. Một chứng từ đổi trạng thái ba lần sẽ có ba dòng raw. Nếu `stg` không khử trùng, mọi join ở `core` fan-out và số liệu bị nhân lên nhiều lần.

```sql
-- tenants/<source>/models/staging/stg_invoice.sql
{{ config(materialized='table') }}

with scan as (
    -- Thời điểm bắt đầu lần quét thành công gần nhất. Không có dòng nào thì
    -- mọi CTE dưới đây rỗng theo, và model rỗng — không phải model đầy dữ
    -- liệu cũ trông như vẫn đúng.
    select max(started_at) as started_at
    from {{ source('raw', 'sync_log') }}
    where entity = 'invoice'
      and status = 'ok'
),
latest as (
    select distinct on (external_id)
        payload,
        r.fetched_at
    from {{ source('raw', 'records') }} r
    join scan on r.fetched_at >= scan.started_at
    where source = '{{ var("source") }}'
      and entity = 'invoice'
    order by external_id, r.fetched_at desc
)
select
    payload->>'id'                          as invoice_id,
    payload->>'code'                        as invoice_no,
    payload->>'customerId'                  as customer_id,
    payload->>'branchCode'                  as branch_id,
    (payload->>'docDate')::date             as doc_date,
    (payload->>'deliveryDate')::date        as delivery_date,
    upper(payload->>'status')               as status_raw,
    coalesce(payload->>'currency', 'VND')   as currency,
    coalesce((payload->>'exchangeRate')::numeric(18,6), 1) as fx_rate,
    (payload->>'total')::numeric(18,2)      as gross_amount,
    (payload->>'discount')::numeric(18,2)   as discount_amount,
    fetched_at
from latest
```

**Vì sao lọc theo lần quét gần nhất: đó là cách duy nhất thấy được chứng từ bị xóa.** Hệ nguồn không phát tombstone — chứng từ bị xóa chỉ đơn giản thôi xuất hiện. `raw.records` thì append-only, nên bản ghi cũ nằm đó mãi và `distinct on` vẫn coi nó là hiện hành. Ghép hai điều đó lại, một hóa đơn bị xóa ở ERP sẽ ở lại trong fact vĩnh viễn, doanh thu cao hơn thực tế, và **build vẫn xanh**.

Thứ duy nhất nói lên một chứng từ đã biến mất là việc nó vắng mặt trong một lần quét mà ta biết chắc là đầy đủ. §3.5 làm cho mọi lần chạy đều là một lần quét đầy đủ; mệnh đề `fetched_at >= scan.started_at` ở đây là chỗ dữ kiện đó được dùng. Bản ghi nào nguồn còn khẳng định trong lần quét ấy thì `do update set fetched_at` đã đẩy `fetched_at` lên; bản ghi nào không, rụng lại phía sau mốc và rơi khỏi model.

Ba điều kiện phải cùng đúng, và không điều nào tự bảo vệ được mình:

- **Chỉ lần chạy thành công mới có thẩm quyền.** `status = 'ok'` là chỗ ghi điều đó. Một lần chạy hỏng giữa chừng thấy thiếu chứng từ vì nó dừng sớm, không phải vì chúng bị xóa.
- **Lần chạy phải quét đủ kỳ.** Nếu về sau có thêm chế độ quét cửa sổ hẹp, `sync_log` phải phân biệt được hai loại trước khi chế độ đó tồn tại — nếu không, một lần quét một tháng sẽ xóa sạch mười một tháng còn lại khỏi model. Lần chạy **tiếp tục** một cursor dở dang là nửa sau của cùng một lần quét, nên dòng `sync_log` của nó mang `started_at` của lúc lần quét bắt đầu (`raw.sync_state.walk_started_at`, 25/09/2026): ghi từ lúc lần chạy đó bắt đầu thì các trang lần trước đã thu rụng lại phía sau mốc và biến khỏi model dù vẫn nằm trong raw. Cursor không có mốc bắt đầu (để lại bởi bản trước khi có cột này) thì quét lại từ đầu: lặp trang tốn băng thông, bỏ trang mất dòng.
- **`fetched_at` phải được làm tươi trên payload trùng.** Đó chính là `do update set fetched_at` ở §3.5. Đổi nó về `do nothing` trong một lần tối ưu hóa sau này thì mọi chứng từ không đổi sẽ biến mất khỏi báo cáo — §10 đã liệt kê nguy cơ đó, và đây là lý do thứ hai nó phải ở nguyên.
- **Chỉ đọc những gì lần quét ấy có thể thấy** (25/09/2026). Một lần quét sau đó hỏng giữa chừng — hoặc đang chạy trong lúc build — đã ghi một phần những gì nó thấy. Dòng nó khẳng định lại mang `fetched_at` mới hơn và vẫn ở lại, vì lần quét hoàn tất đã thấy nó; nhưng dòng nó là lần đầu ghi thì không, và `first_seen_at` — không bao giờ cập nhật — là thứ phân biệt hai loại: `r.first_seen_at <= scan.finished_at`. Cận trên đặt lên `fetched_at` thì sai, vì `do update` đã đẩy `fetched_at` của dòng cũ qua mốc. Và mọi model trong một lần build đọc **cùng một** lần quét: `xdos dbt prepare` đọc đồng hồ của cơ sở dữ liệu, ghi vào `raw.build_log.scans_as_of` và truyền `scans_as_of` làm biến, macro chỉ nhận lần quét `finished_at <= scans_as_of` — không có biến (fixture, chạy tay) thì lấy lần quét hoàn tất mới nhất. Không ghim thì một lần quét kết thúc giữa hai model của cùng một build được model sau đọc mà model trước không, và dòng chứng từ nối vào một header model kia chưa thấy.

Chưa có lần quét thành công nào thì `scan` không có `started_at`, `join` không khớp dòng nào, và model rỗng. Rỗng là fail-closed đúng nghĩa ở đây, và `assert_core_not_empty` (§4.6) là thứ biến nó thành tiếng chuông thay vì một bảng trống im lặng.

**Dedupe theo `external_id`, không theo `payload->>'id'`.** Biểu thức JSONB không dùng được index `(entity, external_id, fetched_at desc)` và sẽ sort toàn bộ partition mỗi lần chạy. `external_id` là chính giá trị mà ETL đã trích từ `id_field`, nên hai cách cho cùng kết quả — chỉ khác là một cách dùng được index. Phụ thêm: bớt một chỗ có thể lệch giữa `id_field` trong cấu hình và biểu thức trong SQL.

**Materialize thành `table`, không phải `view`,** vì `core` quét nó nhiều lần mỗi lần chạy.

#### Dòng hàng bung từ payload chứng từ

Nếu `invoice_line` là một entity raw riêng thì khi một dòng hàng bị xóa, nguồn trả về header mới không còn dòng đó, nhưng bản ghi cũ vẫn nằm trong raw và `distinct on` vẫn coi là hiện hành. Số liệu bị thừa vĩnh viễn, kể cả khi dựng lại toàn bộ fact.

Bung trong dbt từ payload hiện hành thì dòng đã xóa tự động biến mất:

```sql
-- tenants/<source>/models/staging/stg_invoice_line.sql
{{ config(materialized='table') }}

with latest as (
    select distinct on (external_id) payload, fetched_at
    from {{ source('raw', 'records') }}
    where source = '{{ var("source") }}' and entity = 'invoice'
    order by external_id, fetched_at desc
)
select
    payload->>'id'                     as invoice_id,
    ln->>'lineId'                      as invoice_line_id,
    ln->>'itemId'                      as item_id,
    (ln->>'qty')::numeric(18,3)        as qty,
    (ln->>'netAmount')::numeric(18,2)  as net_amount,
    (ln->>'cogsAmount')::numeric(18,2) as cogs_amount,
    fetched_at
from latest
cross join lateral jsonb_array_elements(
    case when jsonb_typeof(payload->'lines') = 'array'
         then payload->'lines'
         else '[]'::jsonb
    end
) ln
```

**Bọc `jsonb_typeof` là bắt buộc.** `jsonb_array_elements` raise error chứ không trả rỗng khi đầu vào không phải mảng, nên một bản ghi duy nhất làm sập toàn bộ `dbt build`:

| `payload->'lines'` | Không bọc | Có bọc |
|---|---|---|
| thiếu key (SQL NULL) | 0 dòng | 0 dòng |
| `[]` | 0 dòng | 0 dòng |
| `null` (JSON null) | **ERROR: cannot extract elements from a scalar** | 0 dòng |
| `{}` hoặc chuỗi | **ERROR: cannot extract elements from an object** | 0 dòng |

Nhiều hệ nguồn trả `"lines": null` cho chứng từ chưa nhập dòng nào.

Cách này cũng loại bỏ nhu cầu định nghĩa cách gắn khóa cha vào bản ghi con — với `jsonb_array_elements` thì `invoice_id` lấy trực tiếp từ payload header.

> **Nếu hệ nguồn cấp dòng hàng qua endpoint riêng:** phải thêm entity `invoice_line` và xử lý tombstone bằng cách khác — đối chiếu tập `invoice_line_id` hiện có với danh sách dòng mà header khai báo, loại những dòng không còn được nhắc tới.

#### Model core

```sql
-- models/core/fact_sales_line.sql
{{ config(
    materialized='table',
    grants={'select': ['app_reader', 'cube_reader']},
    post_hook="{{ branch_rls(this, 'branch_id') }}",
    indexes=[
      {'columns': ['revenue_date'], 'type': 'btree'},
      {'columns': ['doc_date'], 'type': 'btree'},
      {'columns': ['customer_id']},
      {'columns': ['branch_id']}
    ]
) }}

with rule as (
    select coalesce(
        (select value from {{ ref('cfg_metric_rule') }} where key = 'revenue_date'),
        'doc'                                  -- mặc định tường minh
    ) as revenue_date
)
select
    l.invoice_line_id,
    l.invoice_id,
    l.item_id,
    i.customer_id,
    i.branch_id,
    i.doc_date,
    i.delivery_date,
    case when rule.revenue_date = 'delivery'
         then i.delivery_date else i.doc_date end   as revenue_date,
    i.currency,
    i.fx_rate,
    l.qty,
    l.net_amount                          as net_amount_orig,
    l.net_amount  * i.fx_rate             as net_amount,
    l.cogs_amount                         as cogs_amount    -- đã ở nội tệ; null khi kỳ chưa tính giá vốn
from {{ ref('stg_invoice_line') }} l
join {{ ref('stg_invoice') }}      i using (invoice_id)
join {{ ref('cfg_status_map') }}   m on m.status_raw = i.status_raw
cross join rule
where m.is_revenue
```

**`cogs_amount` không nhân tỷ giá — quy ước.** Cảnh báo trước đây đặt ra khả năng giá vốn đã ở nội tệ ngay từ đầu trong khi `net_amount` mới là số ngoại tệ; đó là trường hợp thường gặp: giá vốn là một bút toán nội tệ riêng trên chính dòng chứng từ, còn doanh thu mang số ngoại tệ kèm tỷ giá. Nhân thêm tỷ giá ở đây làm biên gộp âm ở **mọi** chứng từ ngoại tệ, nên dòng nhân đã bị bỏ. Nếu về sau có hệ nguồn ghi giá vốn bằng tiền chứng từ, khác biệt đó thuộc về một dòng `cfg_metric_rule`, không phải một nhánh `if` ở đây.

**Giá vốn tới sau doanh thu, và `null` là cách nói điều đó.** Một hệ nguồn có thể tính giá vốn theo giá bình quân và ghi vào cuối kỳ, trong khi doanh thu ghi ngay lúc lập chứng từ. Giữa hai thời điểm ấy ô giá vốn trống. Để nó thành `0` thì biên gộp bằng **100%** trên mọi dòng chưa tính giá vốn — một con số sai trông hoàn toàn hợp lý, xuất hiện đúng ở kỳ gần nhất mà người ta nhìn nhiều nhất.

Quy ước: `cogs_amount` là `null` khi nguồn chưa ghi giá vốn, và mọi measure liên quan tới biên gộp phải chịu được `null` (§5.3). Việc dịch "ô giá vốn trống của hệ nguồn này" thành `null` là chuẩn hóa kỹ thuật, nên nó nằm ở `stg` chứ không phải ở đây — `core` chỉ nhận một cột đã có nghĩa. Chọn `null` thay vì `0` cũng là để phép cộng nói thật: `sum` bỏ qua `null`, còn `0` thì âm thầm kéo trung bình xuống.

**Không dùng incremental ở giai đoạn đầu.** Incremental theo watermark có ba lỗ hổng: header đổi trạng thái mà dòng hàng không đổi thì fact không cập nhật; chứng từ sửa lùi ngày lọt lưới; dòng hàng bị xóa tồn tại vĩnh viễn vì raw không có tombstone. Dựng lại toàn bộ bảng giải quyết **hai lỗ hổng đầu** mà không cần cơ chế nào.

Lỗ hổng thứ ba thì không: dựng lại fact từ `raw` không xóa được thứ vẫn còn nằm trong `raw`. Nó được xử lý ở tầng dưới — `stg` chỉ lấy bản ghi mà lần quét đầy đủ thành công gần nhất còn nhìn thấy. Chỗ này từng được ghi là "giải quyết cả ba"; đó là sai, và cái sai kiểu ấy tự nó là một chế độ hỏng im lặng: nó khiến người đọc tin rằng một vấn đề đã có chủ.

```
ponytail: materialized='table', dựng lại toàn bộ mỗi lần chạy.
Khi thời gian dựng vượt ~10 phút, chuyển sang incremental theo cửa sổ ngày:

  pre_hook="{% if is_incremental() %}
              delete from {{ this }}
              where doc_date >= current_date - interval '90 days'
            {% endif %}"
  ... and i.doc_date >= current_date - interval '90 days'

Xóa nguyên cửa sổ rồi ghi lại — bắt được cả sửa, cả xóa, cả lùi ngày.
delete+insert của dbt KHÔNG bắt được xóa: nó chỉ xóa những khóa có mặt
trong lô mới. Phải dùng pre_hook.
Kèm `dbt build --full-refresh` định kỳ cho thay đổi ngoài cửa sổ.
post_hook RLS vẫn phải chạy — incremental không miễn trừ (§5.6).
```

**`revenue_date` tính ngay tại `core`.** Cube là API mở — để `doc_date`/`delivery_date` cho client tự chọn thì quy tắc của triển khai không được thực thi, và hai client sẽ ra hai con số khác nhau cho cùng một chỉ số. Cube lấy `revenue_date` làm chiều thời gian chính; hai cột kia vẫn còn để khoan sâu khi đối chiếu.

CTE `rule` với `coalesce` luôn trả đúng một dòng nên `cross join` an toàn. Viết thẳng `cross join (select value ... where key = ...)` thì thiếu dòng cấu hình sẽ làm bảng **rỗng hoàn toàn** trong khi `dbt build` vẫn xanh — vi phạm nguyên tắc 6. Nếu `cfg_metric_rule` có hai dòng trùng key, scalar subquery raise error và build đỏ; đó cũng là fail-closed, và test `unique` ở §4.6 chặn từ trước.

**Quy đổi tiền tệ bằng tỷ giá của chính hệ nguồn.** Không tự dựng bảng tỷ giá, không gọi API tỷ giá ngoài. NFR-1 yêu cầu khớp dữ liệu nguồn, nên phải dùng đúng con số nguồn đã dùng. Giữ `net_amount_orig` để truy nguyên.

#### Các fact ngoài bán hàng

Ngày 2026-09-15, `core` được mở rộng từ một fact thành bộ fact mà một bảng điều hành cần:
đơn hàng, mua hàng, phải thu / phải trả kèm tuổi nợ theo tháng, thu chi và số dư tiền, xuất
nhập và tồn kho, sổ cái, kế hoạch. Grain của từng bảng, hợp đồng cột mà staging của mỗi
nguồn phải tạo ra, và các seed mới nằm ở [`docs/core-model.md`](docs/core-model.md).

Hai quy tắc đi kèm, cả hai đều là hệ quả của fail-closed:

- **Một model `core` chỉ được dựng khi nguồn của triển khai cấp đủ entity staging nó
  đọc** (`vars.provides` trong `dbt_project.yml`, macro `provided()`). Nguồn không có sổ
  cái thì không có `fact_gl_entry` — không có bảng, không có cube, không có ô — chứ không
  phải một bảng rỗng qua được mọi test đếm và hiện toàn số 0.
- **Số dư là bảng dẫn xuất, không thu thập**: số dư đầu kỳ nguồn khai + mọi phát sinh sau
  đó. Số dư và phát sinh vì thế không bao giờ lệch nhau, và "cuối tháng 8" là một dòng chứ
  không phải phép suy ngược từ trạng thái hôm nay.

Ledger-first cho lãi lỗ và tiền, document-first cho tồn kho, đơn hàng, và cho công nợ **khi
nguồn có sổ công nợ** — vì sổ cái không biết ngày đến hạn, số lượng theo kho, hay đơn đã
giao chưa. Chỗ cùng một khoản tiền được khai hai lần (dòng bán hàng và tài khoản doanh thu)
có một test giữ hai bên khớp nhau.

**Công nợ dẫn xuất từ sổ cái (16/09/2026).** Nguồn không có sổ công nợ — không endpoint
chứng từ, không phân bổ phiếu thu cho hóa đơn — vẫn có `fact_ar_document`,
`fact_ar_settlement`, `fact_ar_aging_snapshot`, với điều kiện cung cấp `gl_entry` **và**
`ar_opening` (số dư theo khách hàng × chi nhánh vào ngày lịch sử bắt đầu). Mỗi bút toán Nợ
tài khoản role `receivable` là một chứng từ, mỗi bút toán Có là một khoản giảm; khoản giảm
áp lên chứng từ của cùng khách hàng **cũ nhất trước**, đầu kỳ là chứng từ cũ nhất; phần
giảm vượt mọi chứng từ là một chứng từ `unapplied_credit` tổng bằng 0 và số mở âm, để tổng
số mở theo khách hàng bằng sổ cái đến đồng — `assert_ar_open_matches_ledger` giữ điều đó.
Cách chia số dư ra từng chứng từ là quy tắc nghiệp vụ (ghi ở
`docs/business-rules.md`); số dư theo khách hàng là của sổ cái. Ngày đến hạn
lấy từ `payment_terms_days` của khách hàng, một cột hợp đồng mới; đầu kỳ đến hạn ngay ngày
đầu kỳ vì không biết tuổi trước đó. Quy tắc nằm ở `core` chứ không ở staging vì tài khoản
nào là phải thu do `cfg_account_map` quyết, và vì phân bổ là quy tắc chứ không phải dữ
liệu. Phải trả là ảnh gương, cùng macro (`ledger_documents.sql`).

**Đường dẫn xuất từ sổ cái phải được khai, không suy từ việc có sổ cái (16/09/2026).** `vars.derives` trong `dbt_project.yml`, cạnh `provides`, liệt kê theo nguồn những họ fact mà sổ cái của nguồn đó đủ sức thay sổ riêng: `receivables`, `payables`, `purchases`, `stock`. Mỗi đường là một quy tắc áp lên sổ cái, và sổ cái có mang đủ thứ quy tắc cần hay không là sự thật về nguồn phải được nói ra. Ví dụ: một sổ cái có bút toán xuất thành phẩm mà không có bút toán nhập — vì hệ đó không ghi nhập kho thành phẩm qua sổ cái — sẽ cho tồn kho dẫn xuất âm. Nguồn như vậy không khai `stock`; tồn kho vắng trên cockpit thay vì sai. `source conform` đọc cả `derives`: sổ cái + đầu kỳ chỉ là "phải thu" khi họ đó được khai.

**Tồn kho và mua hàng cùng khuôn (16/09/2026).** Nguồn không có sổ kho: `fact_inventory_movement` từ các dòng sổ cái role `inventory` có mã hàng (`gl_entry` mang thêm `item_id`, `warehouse_id`, `qty`, null ở dòng khác), dấu theo dấu bút toán; `fact_purchase_line` từ mọi dòng Nợ của bút toán có Có role `payable` — hàng lẫn dịch vụ, vì khoản phải trả là thứ đã mua chịu — thuế GTGT của bút toán rải theo tỷ lệ. Bút toán giữa hai tài khoản kho trong cùng một kho (nguyên liệu vào bán thành phẩm) thành một nhập và một xuất cùng khoá, triệt tiêu — đúng, vì kho vẫn giữ nó. Chứng minh trên `fixture_ledger`.

**Vì sao bắt buộc phải có đầu kỳ, kể cả khi nó bằng không.** Không có nó, mọi khoản thu sau
ngày bắt đầu lịch sử sẽ được gán cho hóa đơn hệ thống còn giữ, và tuổi nợ đẹp hơn sự thật —
đúng chiều người xem muốn thấy. Một khách thu nhiều hơn ghi nợ trong kỳ có thể là số dư mang
sang, hoặc là tiền trả cho chứng từ chưa vào sổ; chỉ người giữ sổ trả lời được, và câu trả
lời — kể cả "không mang gì sang" — phải được ghi ra bằng một `stg_ar_opening` rỗng tường minh,
không phải bằng việc thiếu file. Nên `provided('gl_entry', 'ar_opening')` là điều kiện, không
phải `coalesce(…, 0)`. Đường này được chứng minh trên nguồn fixture thứ hai, `fixture_ledger`,
vì fixture thứ nhất có sổ công nợ và `core` dùng sổ đó khi có.

### 4.4 Bảng cấu hình nghiệp vụ

| Bảng | Nội dung |
|---|---|
| `cfg_status_map` | Trạng thái nào của hoá đơn bán tính vào doanh thu |
| `cfg_document_status` | Trạng thái nào của đơn hàng, hoá đơn mua, phải thu, phải trả được tính |
| `cfg_account_map` | Vai trò của từng tài khoản sổ cái theo prefix: doanh thu, giá vốn, các nhóm chi phí, tiền, công nợ, tồn kho |
| `cfg_customer_segment` | Nhóm khách nào là xuất khẩu, nội địa, nội bộ tập đoàn |
| `cfg_code_label` | Nhãn cho các mã trong danh mục đối tác |
| `cfg_aging_bucket` | Cách gom ngày quá hạn thành bậc tuổi nợ |
| `cfg_calendar` | Tháng bắt đầu năm tài chính, ngày bắt đầu tuần, mốc lịch xa nhất |
| `cfg_target` | Kế hoạch theo tháng × chi nhánh × chỉ tiêu; rỗng nghĩa là chưa có kế hoạch |
| `cfg_metric_rule` | *(chưa có)* Ngày ghi nhận doanh thu; có trừ hàng trả không; phương pháp tính giá vốn |

File CSV trong repo; đổi nghĩa là commit + deploy + `dbt seed`. Không có giao diện quản trị. Đổi lại có lịch sử thay đổi đầy đủ trong git, truy nguyên được ai đổi định nghĩa nào và khi nào.

```
ponytail: CHƯA BUILD cột `attrs jsonb` pass-through ở `core` cho những
trường chỉ một số triển khai có. Chưa có triển khai nào để mà khác nhau.

Build khi: triển khai thứ hai thật sự thiếu một trường mà mô hình chuẩn
không có chỗ chứa.

Thêm một cột jsonb vào bảng dựng lại toàn bộ mỗi lần chạy là việc của một
dòng — không có lý do gì phải thêm trước.
```

### 4.5 Sinh model `stg` từ cấu hình

#### Hai đường đưa một nguồn về hợp đồng staging

Hợp đồng staging là cố định (§1.1); cái thay đổi theo nguồn là quãng đường từ payload thô tới nó. Có đúng hai đường, và chọn đường nào là chuyện của từng **thực thể**, không phải của cả nguồn:

| Đường | Khi nào | Cái phải viết | Ai viết được |
|---|---|---|---|
| **Khai báo** | Bản ghi nguồn đã có một trường cho mỗi cột hợp đồng, chỉ cần đổi tên, ép kiểu, một phép `apply` trong danh sách trắng | Khối `fields` trong `source.yml`; `xdos dbt gen` sinh `stg_*` | Người triển khai, không cần SQL |
| **Viết tay** | Mọi thứ còn lại: dòng lồng trong header, một payload tách hai thực thể, cột tổng hợp từ nhiều trường, bút toán phải tổng hợp từ sổ cái | `tenants/<nguồn>/models/staging/stg_<thực thể>.sql` trên `raw.records` | Người của dự án |

Đường thứ hai là "lớp ETL" của dự án theo nghĩa thông thường của từ đó, và nó nằm ở dbt chứ không ở Go vì nguyên tắc 1. Không có đường thứ ba: không có bước biến đổi nào giữa hệ nguồn và `raw.records`, kể cả cho một nguồn "gần đúng".

Một đối tác muốn tự lo phần thích nghi thì có một cách duy nhất: đẩy bản ghi **đã đúng hình hợp đồng** qua một trong các kiểu vận chuyển mà nguồn khai báo (§3.4) đọc được. Khi đó với dự án họ là một nguồn đi đường khai báo với `fields` ánh xạ một-một, và spec họ phải theo chính là hợp đồng staging — không có định dạng trung gian nào khác để bảo trì. `dbt/fixtures/fixture/` là bản chạy được của spec đó, và `SOURCE=fixture dbt build` là cách chứng minh một feed như vậy đủ để dựng toàn bộ `core`.

Mở rộng `source.yml` thêm khối `fields` (đã hiện thực 16/09/2026):

```yaml
entities:
  customer:
    path: /api/customers
    records_path: data
    id_field: code
    fields:
      customer_id:     { from: $id,          type: text }                          # định danh collector đã lưu — cách duy nhất chạm tới khóa ghép
      customer_name:   { from: name,      type: text, apply: [trim, nullif_empty] }
      doc_date:        { from: date,         type: date, apply: "date:DD/MM/YYYY" }
      currency:        { from: currency,     type: text, default: "'VND'" }
      fx_rate:         { from: rate,       type: "numeric(18,6)", default: "1" }
      gross_amount:    { from: totals.amount, type: "numeric(18,2)" }
      is_active:       { type: boolean, default: "true" }                           # hằng số: không có from
  ledger:
    staging: gl_entry        # khi tên thực thể nguồn khác tên thực thể staging nó sinh ra
    fields: ...
```

Ba ràng buộc bộ sinh áp lên khối này, đều fail-closed: `type` thuộc danh sách đóng (`text`, `integer`, `bigint`, `boolean`, `date`, `timestamptz`, `numeric(p,s)`); `default` là **literal** — chuỗi trong nháy đơn, số, `true`/`false`/`null` — không bao giờ là biểu thức; và **mọi entity có `fields` phải có phản hồi ghi lại** ở `tenants/<tên>/testdata/<entity>.json`, trong đó mỗi đường `from` phải xuất hiện ở ít nhất một bản ghi. Model bóc một payload; model sinh từ phỏng đoán về payload có những cột chỉ tồn tại trong file. Tên thực thể staging phải thuộc từ vựng hợp đồng — danh sách trong `internal/dbtgen`, và một test giữ nó khớp với thư mục `dbt/fixtures/fixture/models/staging/`.

Để chung một file với cấu hình nguồn, không tách thành seed riêng: đường lấy dữ liệu và đường lấy trường nằm cạnh nhau thì mới soi ra được lỗi ánh xạ.

| File | Nội dung | Tầng |
|---|---|---|
| `tenants/<tên>/source.yml` | Kỹ thuật: lấy dữ liệu ra sao, trường nào là trường nào | Kỹ thuật |
| `tenants/<tên>/models/staging/*.sql` | Kỹ thuật: lớp thích nghi viết tay, và `generated/` do bộ sinh ghi | Kỹ thuật |
| `tenants/<tên>/seeds/cfg_*.csv` | Nghiệp vụ: trạng thái nào tính doanh thu, kỳ kế toán — của triển khai đó, không dùng chung (18/09/2026) | Nghiệp vụ |
| `tenants/<tên>/seeds/*_opening.csv` | Số liệu nguồn giao bằng file: số dư đầu kỳ hệ thống giữ mà không phục vụ qua API (16/09/2026) | Dữ liệu |

**Mọi thứ của một nguồn nằm trong một thư mục, `tenants/<tên>/` (18/09/2026).** `dbt_project.yml` đưa đúng thư mục của nguồn đang dựng vào project bằng đường dẫn theo biến môi trường — `model-paths: ["models", "../tenants/{{ env_var('SOURCE') }}/models"]`, `seed-paths` cùng kiểu với `seeds/`, `macro-paths` với `macros/` (điều một nguồn phải nói về mình đúng một lần — kho nào thuộc cửa hàng nào — thay vì lặp trong từng model) — nên không còn công tắc `+enabled` theo từng nguồn: thư mục của nguồn khác đơn giản là không có trên đường dẫn. Staging nằm dưới `models/` của nguồn chứ không phải thẳng `tenants/<tên>/staging/`, vì hai lẽ: fqn của model tính từ gốc model-path, nên `staging` phải là một thư mục *dưới* gốc thì khối `models.xdos.staging` (schema `stg`, contract) và bộ chọn `--select staging` mới bắt được; và trỏ model-path thẳng vào `tenants/<tên>/` sẽ đưa `source.yml` lên đường dẫn — dbt đọc mọi `.yml` trên model-path như file thuộc tính, hôm nay bỏ qua lặng lẽ, một khóa trùng tên là đọc nhầm. Số liệu một nguồn giao bằng file đi vào `tenants/<tên>/seeds/`, `stg_<entity>` của nguồn đọc seed đó bằng một dòng (`opening_from_seed`), và bên cạnh file không phải khai gì: macro ghim cột và ép kiểu về hợp đồng, hợp đồng cưỡng chế trên model kiểm kết quả, và macro **từ chối file rỗng ngay lúc đọc** (đếm dòng khi dựng model, sau khi seed đã nạp) — chứ không nhờ một test khai cạnh file mà chủ file có thể bỏ quên; nguồn không có số dư đầu kỳ nói thế bằng model rỗng tường minh, không bằng file. `dbt/seeds/_seeds.yml` chỉ còn khai `cfg_*`. `cfg_*` cũng đi theo từng nguồn: quy tắc nghiệp vụ là của một triển khai, và fixture mang bản `cfg_*` của riêng nó thay vì mượn của khách. Ngoài project dbt chỉ còn khung: `dbt/models/` (core, `_stg_models.yml`, `_sources.yml`), `dbt/seeds/_seeds.yml`, macro, test. Một hệ quả phải xử lý: hợp đồng khai mọi thực thể mà trên project chỉ có thư mục của nguồn đang dựng, nên với nguồn không cung cấp đủ, dbt cảnh báo mỗi khai báo và mỗi test dưới nó không có model — năm dòng một thực thể, mỗi lần dựng. Hai sự kiện đó (`NoNodeForYamlKey`, `NodeNotFoundOrDisabled` — cái sau chỉ bắn cho test, `ref` sai trong model vẫn là lỗi) được tắt trong `dbt_project.yml`, và thứ chúng từng bắt được chuyển thành test Go trong `internal/contract`, chính xác hơn: `_stg_models.yml` khai đúng một model cho mỗi thực thể trong từ vựng, mỗi khai báo core có file, mỗi `ref` trong test đơn lẻ trỏ vào model có thật; `xdos source conform` giữ mỗi nguồn mang đủ bộ `cfg_*` đã khai. Phương án bị loại: giữ staging và seed trong project dbt, bật theo `SOURCE` bằng `+enabled` (`dbt/models/staging/<nguồn>/`, `dbt/seeds/<nguồn>/`, chọn 16/09/2026, bỏ 18/09/2026) — lý do loại `tenants/` khi đó là "ngoài project dbt, phải mount thêm, không test seed nào chạm tới", và hai trong ba không đúng: dbt render `env_var` trong `model-paths`/`seed-paths` (kiểm chứng trên dbt 1.12.4), và `_seeds.yml` áp theo tên; cái còn lại là một dòng mount `./tenants:/tenants:ro` mà service `etl` đã có sẵn. Cái giá của phương án cũ là file của một khách rải ở ba chỗ. Và nạp qua collector vào `raw.records` (một năng lực collector mới cho một file vài trăm dòng giao một lần). Giả định của cách đặt này: một triển khai một nguồn — thư mục theo `SOURCE`, và `staging/` (thuộc về ERP) nằm cùng chỗ với `seeds/` và `.env` (thuộc về khách). Hai khách chạy cùng một ERP sẽ phải nhân đôi `staging/`; chưa có bằng chứng cần tách, nên chưa tách.

#### Sinh mã, không phải macro lúc chạy

```bash
xdos dbt gen --config tenants/<tên>/source.yml --out tenants/<tên>/models/staging/generated
```

Thư mục sinh nằm **trong thư mục của nguồn**, không phải một `staging/generated/` chung: `model-paths` chỉ đưa thư mục của nguồn đang dựng vào project (`../tenants/{{ env_var('SOURCE') }}/models`), và thư mục con đi theo thư mục cha. Một thư mục chung sẽ bật model sinh cho nguồn B khi đang dựng nguồn A — model đọc `raw` với `source = A`, ra bảng rỗng, và `provides` không nói gì.

Sinh ra file `.sql` đọc được, commit vào git được, `git diff` được. Ba lý do chọn sinh mã thay vì macro dbt đọc seed lúc parse:

1. **Đọc được.** Ánh xạ sai làm số liệu sai; khi truy nguyên, cần dán được câu SQL vào `psql`, không phải suy luận qua một macro Jinja.
2. **Review được.** Đổi một dòng YAML sinh ra một diff SQL cụ thể trong pull request.
3. **Không có bẫy bootstrap.** Macro dùng `run_query` đọc seed sẽ hỏng lúc parse trên database trống, vì seed chưa tồn tại.

Chạy `xdos dbt gen --check` trong CI: không ghi gì, fail nếu thư mục khác thứ cấu hình sinh ra — file sẽ được ghi, file cũ sẽ bị gỡ. Bộ sinh chỉ ghi đè và gỡ file mang dòng đầu do chính nó viết; một file không có dấu đó trong thư mục sinh là lỗi, không phải thứ để dọn.

**Ràng buộc thứ tự:** bộ sinh chỉ được đọc `source.yml`, **không được đọc `cfg_*`**. Nối thêm phụ thuộc đó thì `xdos dbt gen` phải chạy sau `dbt seed`, và thứ tự lệnh ở §4.8 sai mà không có gì báo.

#### Bộ sinh nhường file viết tay

Tên model phải duy nhất toàn dự án — hai file cùng tên ở hai thư mục là lỗi `duplicate model name` và dự án không parse được. dbt không có cơ chế override. Nên cơ chế đúng là **bộ sinh kiểm tra trước khi ghi**:

```
xdos dbt gen ...
  → thấy tenants/<source>/models/staging/stg_invoice_line.sql đã tồn tại (thư mục cha của --out)
  → bỏ qua entity 'invoice_line', in: "stg_invoice_line.sql  hand-written model kept, nothing generated"
```

Chỉ có đúng một file tồn tại tại mọi thời điểm.

| Tình huống | Xử lý |
|---|---|
| Trường tính từ nhiều trường nguồn | `stg` viết tay |
| Một payload tách thành hai thực thể theo điều kiện | `stg` viết tay |
| Dòng hàng lồng trong header | `stg` viết tay (`jsonb_array_elements`, §4.3) |
| Ngày giờ định dạng lạ | `type: date, apply: "date:DD/MM/YYYY"` |
| Trường chỉ một triển khai có | cột `attrs jsonb` pass-through ở `core` |
| Số âm biểu diễn bằng ngoặc đơn `(1.234)` | `stg` viết tay |

#### `apply` là danh sách trắng

```
upper | lower | trim | nullif_empty | date:<format Postgres>
```

Viết một từ hoặc một danh sách; áp theo thứ tự viết lên giá trị văn bản, rồi mới ép kiểu. `date:` là phép ép kiểu nên phải đứng cuối và chỉ đi với `date`/`timestamptz`.

**Không cho phép SQL tùy ý trong cấu hình.** Vừa là lỗ chèn SQL, vừa biến cấu hình thành mã không có test, không type check, không debug được.

Dùng thẳng format string của Postgres (`DD/MM/YYYY`) chứ không phải layout kiểu Go: biến đổi này chạy trong SQL, nên để bộ sinh phải dịch giữa hai hệ ký hiệu là thêm một chỗ sinh SQL sai mà không ai để ý.

### 4.6 Kiểm thử dữ liệu

Bốn lớp, theo thứ tự giá trị tăng dần:

1. **Test kỹ thuật** (`unique`, `not_null`, `relationships`) — bắt lỗi ETL. Bắt buộc `unique` trên khóa của mọi model `stg`; đó là lưới bắt lỗi khử trùng ở §4.3. Thêm `unique`/`not_null` trên `cfg_metric_rule.key` và `cfg_status_map.status_raw`.
2. **Test miền giá trị** (`accepted_range`, `accepted_values`) — thêm `accepted_values` cho `currency` để phát hiện ngay bản ghi ngoại tệ đầu tiên.
3. **Test "bảng không được rỗng"** — `assert_core_not_empty.sql` khẳng định mọi `core.fact_*` có ít nhất một dòng sau khi build. Cần thiết vì Cube phục vụ từ pre-aggregation, nên một fact rỗng có thể mất hàng giờ mới lộ ra trên giao diện.
4. **Test đối chiếu** — tổng ở `core` khớp tổng ở `stg` trong ngưỡng NFR-1. Đây là lớp bắt lỗi thật.

Ngoài ra bật `freshness` trên source để phát hiện ETL dừng âm thầm trước khi giao diện hiển thị dữ liệu cũ.

**Lớp 0 — hợp đồng cột, cưỡng chế lúc build (16/09/2026).** Mọi model `stg` mang `contract: enforced` trong `models/staging/_stg_models.yml`: tên cột, kiểu cột, đúng số cột — thiếu, thừa hay lệch kiểu thì `dbt build` dừng ngay ở model đó với bảng liệt kê từng cột sai, trước khi `core` chạm tới. Một file cho mọi nguồn, vì hai thư mục dưới `staging/` là hai cách viết của cùng một bảng và file này là thứ nói bảng đó là gì. Số tiền khai `numeric` không kèm độ chính xác: dbt so tên kiểu, mỗi nguồn giữ scale hệ của nó lưu. Cột chỉ một nguồn có mà không tile nào đọc thì không vào `stg` — raw vẫn giữ nguyên payload để truy nguyên; `invoice_line.order_line_id` nằm trong hợp đồng vì đó là cách một nguồn không bao giờ đóng đơn hàng biết đơn đã giao đến đâu.

### 4.7 Lịch sử thay đổi chiều (SCD type 2)

```
ponytail: CHƯA BUILD. Không chỉ số nào ở §1.2 cần thuộc tính chiều tại thời
điểm giao dịch — doanh thu, giá vốn, biên gộp, tồn theo tuổi, lead time đều
đọc chiều hiện tại là đủ.

Build khi: có báo cáo thật hỏi "doanh thu theo vùng của khách LÚC PHÁT SINH".

Cái giá của việc hoãn là thật và không đối xứng: snapshot chỉ ghi lại được
thay đổi kể từ lúc bật. Hoãn sáu tháng là mất sáu tháng lịch sử chiều, không
dựng lại được từ raw vì raw chỉ có payload hiện hành của mỗi bản ghi.
Nếu nghi ngờ sẽ cần, bật sớm rẻ hơn bật đúng lúc.
```

```sql
{% snapshot snap_customer %}
{{ config(
    target_schema='snapshots',
    unique_key='customer_id',
    strategy='check',
    check_cols=['region_code', 'price_group', 'sales_rep_id']
) }}
select * from {{ ref('stg_customer') }}
{% endsnapshot %}
```

Cần thiết cho các truy vấn lịch sử: thuộc tính chiều tại thời điểm phát sinh giao dịch khác với thuộc tính hiện tại.

### 4.8 Lệnh vận hành

```bash
xdos source validate --config tenants/<tên>/source.yml
xdos dbt gen --config tenants/<tên>/source.yml --out tenants/<tên>/models/staging/generated
xdos dbt gen --config tenants/<tên>/source.yml --out tenants/<tên>/models/staging/generated --check   # CI

dbt deps
dbt seed
dbt build                                                    # run + test + snapshot
dbt build --select state:modified+ --state ./prod-manifest   # CI
dbt build --full-refresh                                     # định kỳ
dbt source freshness
dbt docs generate

xdos rls verify --tenant <tên>     # SAU dbt build, không phải trước
```

Dùng `dbt build` thay vì `dbt run` vì nó dừng nhánh con khi test cha thất bại — dữ liệu sai không lan xuống `core`.

---

## 5. Lớp ngữ nghĩa và phân quyền

### 5.1 Vì sao cần lớp ngữ nghĩa

Cube cung cấp một **API truy vấn tổng quát**: client mô tả muốn measure nào, cắt theo chiều nào, ở độ mịn thời gian nào, không cần endpoint riêng cho từng widget.

```json
{
  "measures": ["Sales.net_revenue", "Sales.gross_margin"],
  "dimensions": ["Sales.branch_id", "Customers.channel"],
  "timeDimensions": [{ "dimension": "Sales.revenue_date", "granularity": "month" }]
}
```

Cùng với đó, Cube cung cấp cache tầng pre-aggregation và một điểm chặn phân quyền ở phía server.

### 5.2 Ranh giới trách nhiệm

| Việc | Thuộc về |
|---|---|
| Bóc JSONB, ép kiểu, làm sạch | dbt (`stg`) |
| Join, áp quy tắc `cfg_*`, chọn `revenue_date`, quy đổi tiền tệ | dbt (`core`) |
| Định nghĩa measure, tỷ lệ, so sánh kỳ | Cube |
| Lọc theo phạm vi, cache, pre-aggregation | Cube |
| Xác thực người dùng, ký token | `xdos serve` |
| Bố cục, tương tác, chọn biểu đồ | Frontend |

**Phép thử khi phân vân:** nếu hai triển khai có thể trả lời khác nhau, nó thuộc về dbt + `cfg_*`. Nếu mọi triển khai tính giống nhau và chỉ khác cách cắt, nó thuộc về Cube.

### 5.3 Cấu hình Cube

#### Biến môi trường bắt buộc

```bash
CUBEJS_DEV_MODE=false          # BẮT BUỘC. true = bỏ qua xác thực JWT + mở playground
CUBEJS_API_SECRET=<khóa>       # phải trùng khóa mà xdos dùng để ký JWT
CUBEJS_DB_USER=cube_user       # thành viên cube_reader, KHÔNG phải app_reader (§5.6)
CUBEJS_CUBESTORE_HOST=cube-store   # BẮT BUỘC — không có thì Cube từ chối phục vụ
CUBEJS_CUBESTORE_PORT=3030         # ghi tường minh, không dựa vào mặc định của image
```

Ở chế độ dev, Cube bỏ qua toàn bộ xác thực JWT và mở playground. `xdos rls verify` kiểm cả năm dòng này.

Hai dòng cuối là kết quả đo ở cổng kiểm chứng §12.4: với `CUBEJS_DEV_MODE=false`, Cube **từ chối phục vụ** khi thiếu chúng — Cube Store là queue và cache driver, không chỉ là chỗ lưu pre-aggregation. Lỗi này ồn ào, nhưng cách sửa gần tầm tay nhất lại là bật `CUBEJS_DEV_MODE=true` cho Cube lên được, và đó là mất toàn bộ xác thực token. `rls verify` kiểm hai biến này để chỗ hỏng nằm ở lúc cấu hình, trước khi ai đó phải sửa gấp lúc khởi động.

Cả hai phải nằm trong `.env` của triển khai và được compose nạp bằng `env_file`, **không** viết thẳng vào khối `environment:` của service — tài liệu của Cube viết theo cách thứ hai. `rls verify` chỉ đọc `.env`; đặt ở chỗ khác thì một stack cấu hình đúng vẫn bị báo hỏng, và cách chữa dễ nhất cho một cảnh báo sai là ngừng chạy kiểm tra.

Trong `docker-compose.yml`, **không publish cổng của Cube ra host**:

```yaml
cube:
  expose: ["4000"]     # chỉ trong network nội bộ; KHÔNG dùng ports:
```

Một dòng `ports:` bỏ quên là toàn bộ điểm chặn ở §5.6 bị đi vòng qua.

#### Schema

```yaml
# cube/model/cubes/sales.yml
cubes:
  - name: Sales
    sql_table: core.fact_sales_line       # quy ước: cube fact = sql_table khớp core.fact_%

    joins:
      - name: Customers
        sql: "{CUBE}.customer_id = {Customers}.customer_id"
        relationship: many_to_one

    dimensions:
      - name: branch_id
        sql: branch_id
        type: string
      - name: revenue_date          # đã áp quy tắc cfg_metric_rule ở dbt
        sql: revenue_date
        type: time
      - name: doc_date              # để khoan sâu khi truy nguyên
        sql: doc_date
        type: time
      - name: currency
        sql: currency
        type: string

    measures:
      - name: net_revenue
        sql: net_amount
        type: sum
      - name: cogs
        sql: cogs_amount
        type: sum
      - name: net_revenue_costed      # chỉ những dòng đã có giá vốn
        sql: net_amount
        type: sum
        filters:
          - sql: "{CUBE}.cogs_amount is not null"
      - name: uncosted_revenue        # phần chưa tính giá vốn, để nhìn thấy được
        sql: net_amount
        type: sum
        filters:
          - sql: "{CUBE}.cogs_amount is null"
      - name: gross_margin
        sql: "{net_revenue_costed} - {cogs}"
        type: number
      - name: gross_margin_pct
        sql: "case when {net_revenue_costed} = 0 then null
                   else {gross_margin} / {net_revenue_costed} end"
        type: number
      - name: invoice_count
        sql: invoice_id
        type: count_distinct          # ⚠ không rollup được — xem bên dưới
```

Mọi measure kiểu tỷ lệ phải bọc `case`: chia cho không trong SQL raise error và làm hỏng cả truy vấn, không chỉ một ô.

**Biên gộp trừ trên cùng một tập dòng, không trừ trên hai tập.** `cogs_amount` là `null` khi hệ nguồn chưa ghi giá vốn (§4.3), và `sum` bỏ qua `null`. Viết `{net_revenue} - {cogs}` thì tử số lấy doanh thu của **mọi** dòng còn số trừ chỉ lấy giá vốn của những dòng đã tính — chênh lệch không phải là biên gộp, nó là phần chưa tính giá vốn đội lốt lợi nhuận. Không có ô nào trống để người xem nghi ngờ; con số chỉ đơn giản là đẹp hơn thực tế, và đẹp nhất ở kỳ gần nhất.

Vì vậy `gross_margin` trừ trên `net_revenue_costed`, và `uncosted_revenue` tồn tại để phần bị bỏ ra không bị giấu đi. Hai measure cạnh nhau nói được điều một measure không nói nổi: biên gộp này tính trên bao nhiêu phần doanh thu.

**Quy ước nhận diện cube fact:** `sql_table` khớp `core.fact_%`. Đây là thứ cho phép `xdos rls verify` tự kiểm "mọi cube fact đều có trong `SCOPED_CUBES`" mà không cần một danh sách thủ công thứ hai phải giữ đồng bộ.

**Cube snapshot không bao giờ được cộng qua hai mốc (2026-09-16).** Các fact số dư — `fact_cash_balance`, `fact_inventory_balance`, `fact_*_aging_snapshot` — giữ một dòng cho mỗi cuối tháng (và hôm nay). `sum` qua một khoảng thời gian trên các bảng này không phải là tổng mà là bội số: mười hai số dư tiền cuối tháng cộng lại là mười hai lần tiền, HTTP 200. Cube không có kiểu measure bán cộng, nên quy tắc đặt ở `queryRewrite` thay vì ở measure: một bảng thứ hai cạnh `SCOPED_CUBES`, `SNAPSHOT_CUBES`, ghi cube snapshot và chiều mốc của nó; truy vấn chạm tới cube trong bảng phải **ghim một mốc** (`is_current = true`, `snapshot_date` bằng một ngày, `dateRange` hai đầu cùng ngày) hoặc **chia theo `snapshot_date` ở độ mịn `day`/`month`** — một ô chỉ chứa một mốc. `week` bị từ chối vì cuối tháng và hôm nay có thể rơi cùng tuần; `quarter`/`year` luôn chứa nhiều mốc. Không đạt thì từ chối, **trước** và **bất kể** phạm vi — token `*` được miễn filter chi nhánh, không được miễn số học. Quy ước nhận diện: `sql_table` khớp `core.fact_%_balance` hoặc `core.fact_%_snapshot`; `rls verify` kiểm mọi cube như vậy có mặt trong `SNAPSHOT_CUBES`, cùng cách với `SCOPED_CUBES`.

Phương án bị loại: measure `number` tự chọn `max(snapshot_date)` trong khoảng truy vấn qua `FILTER_PARAMS` — hỏng ngay khi kết quả chia theo tháng, và SQL sinh ra không đọc ngược lại được thành ý nghĩa.

**Tỷ số bắc qua hai fact do giao diện tính, theo công thức ghi trong hợp đồng (2026-09-16).** DSO, DPO, DIO và mức đạt kế hoạch đều là số dư của một fact chia cho dòng của một fact khác. Measure thuộc về một cube và hai cube fact không bao giờ join, nên tỷ số này không thể là measure. Giao diện hỏi hai vế và chia; công thức — cửa sổ ba tháng lịch đã qua, không phải tháng đang chạy — là một điều khoản của `docs/api-contract.md`, định nghĩa một lần ở đó. Đây là chỗ duy nhất logic nghiệp vụ nằm ngoài Cube, và nó không có detector tự động (§10). Ngưỡng chuyển sang một bảng `fact_kpi_monthly` trong dbt: khi có người dùng đường `app_reader` cần các tỷ số này, hoặc khi có giao diện thứ hai — bảng đó `ref` sáu fact tùy chọn nên chỉ dựng được khi cả sáu tồn tại, và định nghĩa `net_revenue` lần thứ hai.

#### `count_distinct` không trúng pre-aggregation

`count_distinct` không cộng dồn được — không thể gộp số đếm phân biệt của từng ngày thành số đếm phân biệt của tháng. Cube vì thế không phục vụ nó từ rollup; mọi truy vấn chứa nó rơi thẳng xuống Postgres và quét cả bảng fact, vi phạm NFR-2.

| Cách | Rollup được | Đánh đổi |
|---|---|---|
| `count_distinct_approx` (HyperLogLog) | Có | Sai số khoảng 1% |
| Giữ `count_distinct`, thêm pre-agg riêng ở độ mịn thấp nhất cần đếm | Một phần | Thêm một pre-agg phải bảo trì |
| Giữ nguyên, chấp nhận truy vấn chậm | Không | Vi phạm NFR-2 với dữ liệu 3 năm |

Chỉ số nào phải chính xác tuyệt đối thì dùng cách 2; chỉ số mang tính tham khảo dùng cách 1 và đánh dấu là ước lượng trên giao diện.

**Chọn cách nào là chuyện của phép đo.** `count(distinct …)` quét cả bảng fact, nên cách 3 dùng được **với điều kiện** chỉ số này không nằm trên view tải mặc định; điều kiện đó đã ghi vào hợp đồng cho frontend. Đo lại trên phần cứng và khối lượng dữ liệu của chính triển khai.

### 5.4 Dịch vụ xác thực

```go
mux.Handle("POST /api/login",  h.login)     // trả cookie phiên
mux.Handle("POST /api/token",  h.cubeToken) // đổi cookie lấy JWT ngắn hạn cho Cube
mux.Handle("GET  /api/meta",   h.meta)      // dataUpdatedAt, contract
mux.Handle("GET    /api/prefs",       h.listPrefs)  // cấu hình giao diện của tài khoản, theo khoá
mux.Handle("PUT    /api/prefs/{key}", h.putPref)    // JSON bất kỳ, tối đa 64 KB
mux.Handle("DELETE /api/prefs/{key}", h.deletePref)
```

Không có SQL viết tay, không có handler cho từng widget. `/api/prefs` giữ những gì giao diện muốn nhớ cho một tài khoản — bố cục trang, cột bảng, widget người dùng tự tạo — trong `auth.preferences`, một dòng mỗi (tài khoản, khoá); server lưu nguyên giá trị nhận được và không đọc nội dung, nên giao diện thêm khoá mới không cần sửa backend.

JWT cho Cube phải **ngắn hạn (15 phút)** và chỉ chứa những gì `queryRewrite` cần:

```json
{ "tenant": "<tên>", "branchScope": "BM,NL", "exp": 1757480000 }
```

Ngắn hạn vì token này đi ra tới trình duyệt. Frontend gọi `/api/token` để làm mới; cookie phiên là thứ sống lâu, và nó `HttpOnly` nên script không đọc được.

### 5.5 Cơ chế phiên

Cookie ký bằng `crypto/hmac` từ thư viện chuẩn. Không dùng JWT cho phiên đăng nhập — JWT chỉ dùng đúng một chỗ: token ngắn hạn gửi cho Cube, vì Cube yêu cầu định dạng đó.

```
payload = user_id | branch_scope | exp_unix | iat_unix | role
cookie  = base64(payload) + "." + hex(hmac_sha256(key, payload))
```

`iat_unix` (25/09/2026) là lúc phát hành: đổi mật khẩu thì mọi cookie phát trước `users.updated_at` bị từ chối. `role` (25/09/2026) là `admin` hoặc `reader` — quyền làm gì, tách khỏi `branch_scope` là quyền thấy gì: một tài khoản thấy toàn công ty không vì thế mà quản trị được nguồn, secret hay tài khoản, và một quản trị viên có thể bị giới hạn ở một đơn vị. Cả hai được đọc lại từ dòng tài khoản ở mọi request, như scope.

Hạn dùng phải nằm **trong phần đã ký**, không chỉ dựa vào `Max-Age` của cookie: client sửa được `Max-Age`, không sửa được `exp` bên trong chữ ký. Kiểm `exp` ở server trên mọi request.

Ba chi tiết bắt buộc:

- So sánh chữ ký bằng `hmac.Equal`, **không phải `==`** — so sánh chuỗi thoát sớm và làm rò thông tin về chữ ký đúng.
- Cookie đặt `HttpOnly; Secure; SameSite=Lax`.
- Khóa ký nằm trong `.env`, **khác nhau giữa các triển khai**. Dùng chung khóa nghĩa là cookie của triển khai này mở được dữ liệu của triển khai kia.

### 5.6 Phân quyền — hai đường, hai tập role, hai điểm chặn

Pre-aggregation nằm trong Cube Store, nơi Row Level Security của Postgres không với tới. Vì vậy không thể có một điểm chặn duy nhất.

Hai điểm chặn **không chồng lên nhau bảo vệ; chúng phục vụ hai đường đi khác nhau** (nguyên tắc 7):

| Đường đi dữ liệu | Role kết nối | Chặn ở đâu | Kiểm bằng |
|---|---|---|---|
| Frontend → Cube → Cube Store | `cube_user` (∈ `cube_reader`) | `queryRewrite` của Cube | `rls verify --cube` |
| Công cụ BI → Postgres | `bi_user` (∈ `app_reader`) | RLS ở Postgres | `rls verify --db` |
| psql, script vận hành | `ops_user` (∈ `app_reader`) | RLS ở Postgres | `rls verify --db` |
| dbt dựng bảng | `dbt_owner` (chủ sở hữu) | Không bị RLS áp — xem điểm chặn 4 | `rls verify --db` |

**Cảnh báo thiết kế:** Cube dùng pool kết nối riêng và **không chạy `set local`** — không có móc nào để chèn biến phiên theo từng request. Cho `cube_user` vào nhóm có policy fail-closed nghĩa là Cube nhận **zero dòng**: pre-aggregation dựng ra rỗng, giao diện hiện toàn số 0, và không có gì báo lỗi. Đó là lý do phải có hai role nhóm tách bạch.

#### Điểm chặn 1 — `queryRewrite` của Cube, fail-closed

```js
// cube/scope.js
const SCOPED_CUBES = {
  Sales:      'Sales.branch_id',
  Purchases:  'Purchases.branch_id',
  Inventory:  'Inventory.branch_id',
  Pipeline:   'Pipeline.branch_id',
};

// Gom mọi member mà truy vấn chạm tới — kể cả trong filter lồng nhau.
function collectMembers(query) {
  const out = [];
  const walkFilters = (fs = []) => {
    for (const f of fs) {
      if (f.member) out.push(f.member);
      if (f.and) walkFilters(f.and);
      if (f.or)  walkFilters(f.or);
    }
  };
  out.push(...(query.measures ?? []));
  out.push(...(query.dimensions ?? []));
  out.push(...(query.segments ?? []));
  out.push(...(query.timeDimensions ?? []).map((td) => td.dimension));
  walkFilters(query.filters);
  return out;
}

module.exports = {
  contextToAppId: ({ securityContext }) => `app_${securityContext.tenant}`,

  queryRewrite: (query, { securityContext }) => {
    const scope = securityContext?.branchScope;
    if (!scope) {
      throw new Error('thiếu branchScope trong token');   // fail-closed
    }
    if (scope === '*') return query;

    query.filters = query.filters ?? [];                  // có thể undefined
    const touched = new Set(collectMembers(query).map((m) => m.split('.')[0]));

    for (const cube of touched) {
      if (SCOPED_CUBES[cube]) {
        query.filters.push({
          member: SCOPED_CUBES[cube],
          operator: 'in',
          values: scope.split(','),
        });
      }
    }
    return query;
  },
};
```

Bốn chỗ dễ sai, cả bốn đều im lặng:

1. **Thiếu `securityContext` phải ném lỗi**, không phải bỏ qua. Bỏ qua nghĩa là một token hỏng đọc được toàn bộ dữ liệu.
2. **`query.filters` có thể `undefined`.** Cube không luôn khởi tạo mảng này; `.push` trên `undefined` ném `TypeError` và truy vấn chết.
3. **Phải quét cả `timeDimensions`, `filters`, `segments`,** không chỉ `measures` và `dimensions`. Truy vấn dưới đây lọt lưới nếu chỉ quét hai cái sau:

   ```json
   { "measures": ["Customers.count"],
     "timeDimensions": [{ "dimension": "Sales.revenue_date", "granularity": "month" }] }
   ```

   `touched` = `{Customers}` ⇒ không chèn filter nào ⇒ join sang `Sales` không bị giới hạn phạm vi ⇒ rò dữ liệu qua số tổng hợp.
4. **Thêm một cube fact mới mà quên `SCOPED_CUBES` là rò dữ liệu.** Bảng đó phải nằm cạnh danh sách cube trong cùng một file, và `rls verify` kiểm tự động.

> **Cần thử nghiệm trên phiên bản Cube đã ghim (§12 mục 4):** một số phiên bản báo lỗi khi nhận filter trên cube không tham gia truy vấn, số khác bỏ qua. Nếu phiên bản dùng bỏ qua, cân nhắc chèn filter cho **mọi** cube trong `SCOPED_CUBES` — thừa nhưng an toàn hơn trước những đường join mà `collectMembers` chưa lường tới.

#### Điểm chặn 2 — RLS ở Postgres, cho mọi đường không qua Cube

```
ponytail: THIẾT KẾ ĐÃ CHỐT, CHƯA BUILD Ở BẢN ĐẦU.

Điểm chặn này tồn tại để phục vụ §6.4 — công cụ BI ngoài — mà §6.4 tự đánh
dấu "tùy chọn" và không xuất hiện trong §1.2 hay §1.3. Đường còn lại nó phục
vụ là ops_user, và ops được đối xử như credential quản trị giống dbt_owner.

Chưa build: macro branch_rls, post_hook RLS, hai role nhóm, nhóm [db] của
rls verify. Bản đầu chỉ có điểm chặn 1 (Cube).

Build khi: một triển khai thật hỏi cắm Power BI / Metabase / psql cho người
dùng cuối, HOẶC khi ops_user cần bị giới hạn phạm vi chứ không còn là
credential quản trị.

Đảo lại rẻ — thêm macro và post_hook, không sửa gì đã có. Nhưng phải chạy
`dbt build --full-refresh` sau đó để policy bám vào mọi bảng fact.
```


```sql
-- macros/branch_rls.sql, gọi từ post_hook của mọi model fact
{% macro branch_rls(relation, scope_col) %}
  alter table {{ relation }} enable row level security;

  drop policy if exists branch_scope on {{ relation }};
  create policy branch_scope on {{ relation }}
      for select to app_reader
      using (
        current_setting('app.branch_scope', true) = '*'
        or {{ scope_col }} = any(string_to_array(
              current_setting('app.branch_scope', true), ','))
      );

  drop policy if exists cube_full on {{ relation }};
  create policy cube_full on {{ relation }}
      for select to cube_reader
      using (true);            -- Cube tự thực thi phân quyền ở queryRewrite
{% endmacro %}
```

Với `app_reader`: biến chưa đặt ⇒ `current_setting` trả `NULL` ⇒ cả hai vế sai ⇒ **zero dòng**. Quên đặt biến thì kết quả trống và lỗi lộ ra ngay, thay vì rò dữ liệu im lặng.

Với `cube_reader`: đọc được hết ở tầng DB, vì điểm chặn của đường này nằm ở Cube.

```go
// Đường app_reader: đặt biến trong transaction
tx, _ := pool.Begin(ctx)
defer tx.Rollback(ctx)
tx.Exec(ctx, `set local app.branch_scope = $1`, user.BranchScope) // "*" hoặc "BM,NL"
```

`set local` tự reset khi commit hoặc rollback nên an toàn với connection pool.

**Một role không bao giờ được thuộc cả hai nhóm.** Policy trong Postgres hợp lại bằng OR — thuộc cả hai nghĩa là `cube_full` vô hiệu hóa `branch_scope`.

Tạo hai role nhóm trong `internal/db/schema.sql` (chạy lúc `xdos` khởi động), để chúng tồn tại trước khi `dbt build` chạy `create policy` lần đầu:

```sql
do $$ begin
    if not exists (select 1 from pg_roles where rolname = 'app_reader') then
        create role app_reader nologin nobypassrls;
    end if;
    if not exists (select 1 from pg_roles where rolname = 'cube_reader') then
        create role cube_reader nologin nobypassrls;
    end if;
end $$;
```

Cả hai là **role nhóm, không phải user đăng nhập**. User thật (`cube_user`, `bi_user`, `ops_user`) tạo lúc provision với mật khẩu trong `.env`, rồi `grant cube_reader to cube_user;`. Policy khai `to <role nhóm>` áp cho mọi thành viên, nên mật khẩu không nằm trong `schema.sql`.

`grant select` để dbt lo qua `grants={'select': [...]}` — dbt tự áp lại sau mỗi lần dựng bảng, bớt một câu SQL viết tay ở đúng chỗ mà viết sai thì rò dữ liệu.

**`post_hook` là bắt buộc.** dbt dựng lại bảng bằng cách tạo bảng mới rồi swap; **policy và grant không đi theo**. Không có `post_hook`, RLS biến mất sau lần build đầu tiên và không có gì báo.

#### Điểm chặn 3 — không role nào được vượt RLS

Role của Cube, công cụ BI và ops phải **không** có `BYPASSRLS` và không phải superuser. Vi phạm thì policy bị bỏ qua hoàn toàn, không dấu hiệu.

#### Điểm chặn 4 — chủ sở hữu bảng cũng vượt RLS

Postgres không áp policy lên role sở hữu bảng, trừ khi bật `force row level security`. dbt tạo bảng nên `dbt_owner` là chủ sở hữu.

Hệ quả: cấu hình bất kỳ công cụ nào bằng credential của dbt thì RLS bị bỏ qua hoàn toàn.

**Không bật `force row level security`** — nó sẽ chặn chính dbt lúc `insert ... select`. Cách đúng là coi credential dbt như credential quản trị, không bao giờ cấp cho công cụ người dùng, và kiểm bằng máy.

#### Kiểm bằng máy

```
xdos rls verify --tenant <tên>

  [env]
  ✓ CUBEJS_DEV_MODE=false
  ✓ CUBEJS_API_SECRET đặt và đủ dài
  ✓ XDOS_SESSION_KEY tách khỏi CUBEJS_API_SECRET
  ✓ XDOS_DATABASE_URL chạy dưới role tạo bảng
  ✓ CUBEJS_DB_USER không phải role quản trị, cũng không phải chủ sở hữu bảng
  ✓ CUBEJS_CUBESTORE_HOST là tên host, không kèm cổng
  ✓ CUBEJS_CUBESTORE_PORT là số cổng hợp lệ
  ✓ cổng của cube và postgres không publish ra host

  [db]
  ✓ cube_user: ∈ cube_reader, ∉ app_reader, rolsuper=false, rolbypassrls=false
  ✓ bi_user:   ∈ app_reader, ∉ cube_reader, rolsuper=false, rolbypassrls=false
  ✓ không role nào thuộc cả app_reader lẫn cube_reader
  ✓ cube_user, bi_user không sở hữu bảng nào trong core
  ✓ mọi bảng core.fact_* thuộc sở hữu dbt_owner
  ✓ core.fact_sales_line: relrowsecurity=true, có policy branch_scope và cube_full
  ✓ cube_user đọc core.fact_sales_line → CÓ dòng
  ✓ app_reader với scope 'BM' → 0 dòng của phạm vi NL
  ✓ app_reader không set biến → 0 dòng

  [cube]
  ✓ JWT scope 'BM' hỏi Sales.net_revenue theo branch_id → chỉ có BM
  ✓ JWT scope 'BM' hỏi Purchases → chỉ có BM
  ✓ JWT scope 'BM' hỏi Customers.count theo timeDimension Sales.revenue_date → chỉ có BM
  ✓ JWT không có branchScope → Cube trả lỗi, không trả dữ liệu
  ✓ mọi cube có sql_table khớp core.fact_% đều có mặt trong SCOPED_CUBES
  ✓ mọi cube có sql_table khớp core.fact_%_balance / _snapshot đều có mặt trong SNAPSHOT_CUBES
  ✓ mọi pre-aggregation trên cube trong SCOPED_CUBES đều chứa chiều phân quyền (§5.7)
```

Chạy **sau `dbt build`** trong job định kỳ. Ba lý do khác nhau cho ba nhóm:

- `[env]` — một biến đặt sai lúc provision sống mãi mà không ai nhìn lại.
- `[db]` — policy bị mất mỗi lần dbt dựng lại bảng.
- `[cube]` — thêm một cube fact mới mà quên `SCOPED_CUBES` là lỗi người viết, không có gì tự bắt.

Hai kiểm tra cuối cùng rẻ nhất và hữu ích nhất trong cả danh sách.

### 5.7 Pre-aggregation

> **Hiện chưa bật.** Rollup đổi lấy một container, một ràng buộc thế hệ CPU, và một giờ dữ liệu cũ mà `/api/meta` không mô tả được, nên chỉ đáng khi truy vấn thật sự gần chạm ngân sách. Mốc bật lại là một con số: **một truy vấn đo trên phần cứng thật chạm ngưỡng một giây.** Phần dưới đây là thiết kế để bật khi tới lúc đó, và ba luật của nó vẫn nguyên giá trị.


```yaml
pre_aggregations:
  - name: monthly_by_branch
    measures: [net_revenue, cogs, gross_margin]
    dimensions: [branch_id, Customers.channel, Customers.customer_group]
    time_dimension: revenue_date
    granularity: month
    partition_granularity: year
    refresh_key:
      every: 1 hour
```

**Luật 1 — mọi truy vấn của giao diện phải trúng một pre-aggregation.** Cube ghi lại truy vấn nào không trúng; soi log đó định kỳ và bổ sung. Một pre-aggregation phủ được nhiều widget, vì Cube tự gộp thêm từ độ mịn thấp lên cao: một pre-agg theo tháng × phạm vi × kênh phục vụ được cả biểu đồ theo quý, cả tổng toàn bộ, cả bảng theo kênh.

**Luật 2 — mọi pre-aggregation trên cube có phân quyền phải chứa chiều phân quyền.**

`queryRewrite` chèn filter **trước** khi Cube khớp pre-aggregation. Pre-agg nào không chứa `branch_id` thì truy vấn của người dùng bị giới hạn phạm vi không khớp và rơi xuống Postgres — trong khi người dùng có scope `*` (không bị chèn filter) vẫn nhanh.

Triệu chứng khó chẩn đoán: cùng một widget, cùng một dashboard, chỉ khác người đăng nhập. `rls verify` kiểm luật này tự động.

**Luật 3 — measure `count_distinct` không trúng rollup.** Xem §5.3.

`refresh_key: every: 1 hour` khớp NFR-3. `partition_granularity: year` để làm mới chỉ dựng lại phân vùng năm hiện tại.

Cube Store là **cache tái tạo được** — không sao lưu, không đưa vào `pg_dump`. Mất thì dựng lại từ Postgres.

---

## 6. Lớp giao diện

### 6.1 Kênh truy cập

| Kênh | Đường đi | Phân quyền |
|---|---|---|
| Web app (repo `xdos-web`) | Cube REST API, kèm JWT từ `/api/token` | `queryRewrite` (§5.6 điểm chặn 1) |
| Xuất Excel | Web app, dữ liệu từ cùng truy vấn Cube | Thừa hưởng từ trên |
| Công cụ BI ngoài (tùy chọn) | Kết nối Postgres bằng user ∈ `app_reader` | RLS (§5.6 điểm chặn 2) |

Frontend nói chuyện với hai dịch vụ, cùng một origin:

- `POST /api/login`, `POST /api/token`, `GET /api/meta`, `/api/prefs` → `xdos serve`
- `POST /cubejs-api/v1/load` → Cube

### 6.2 Frontend ở repo riêng

`xdos-web` là repo độc lập: CI riêng, nhịp phát hành riêng, rollback riêng.

```
{$DOMAIN} {
    root * /srv/web
    handle /cubejs-api/* { reverse_proxy cube:4000 }
    handle /api/*        { reverse_proxy xdos:8080 }
    handle {
        try_files {path} /index.html
        file_server
    }
}
```

```bash
deploy.sh <tên> --api 1.4.2     # image xdos + cube schema
deploy.sh <tên> --web 1.5.0     # giải nén tarball vào ./web/dist, reload caddy
```

**Một origin duy nhất.** Không CORS, cookie phiên vẫn `SameSite=Lax`. Tách sang domain riêng thì phải mở CORS và chuyển `SameSite=None; Secure` — thêm hai chỗ để cấu hình sai, không đổi lại được gì.

#### Hợp đồng giữa hai repo là Cube schema

Hợp đồng không phải hình dạng JSON của một API trung gian, mà là **tên measure và dimension** trong Cube schema — `Sales.net_revenue`, `Customers.channel`. Đổi tên một measure là phá vỡ một repo mà bạn không build cùng lúc.

> Chỉ **thêm** measure/dimension. Không đổi tên, không xóa trong cùng một số hiệu hợp đồng. Cần đổi thì thêm cái mới, để cái cũ sống thêm một kỳ phát hành, rồi mới bỏ và tăng `SchemaContract`.

```go
const SchemaContract = 1
// GET /api/meta → {"contract": 1, "dataUpdatedAt": "2026-09-10T02:15:00+07:00"}
```

```js
// vite.config.js:  define: { __CONTRACT__: 1 }
if (meta.contract > __CONTRACT__) showReloadBanner()
```

Dùng `>` chứ không phải `!==`: frontend mới hơn backend (đang trong lúc deploy) không nên hiện banner.

`contract` là **số nguyên riêng, không phải version phát hành**. Hai artifact có semver độc lập, nên so hai số đó thì banner bật vĩnh viễn ngay từ lần deploy đầu và người dùng học cách bỏ qua nó.

#### Lệch phiên bản tài nguyên tĩnh

Trình duyệt giữ `index.html` cũ trỏ tới file JS đã bị xóa ⇒ trang trắng cho tới khi hard refresh. Phòng bằng deploy **cộng dồn, không xóa**:

```bash
tar xzf web-1.5.0.tar.gz -C ./web/dist   # đè, không xóa trước
```

Giữ lại asset băm tên của bản trước, chỉ dọn sau vài lần phát hành. `index.html` để `Cache-Control: no-cache`, file có hash trong tên thì `immutable`.

### 6.3 Ràng buộc bắt buộc của giao diện

1. **Hiển thị thời điểm cập nhật dữ liệu**, lấy từ `GET /api/meta`. Hệ thống có độ trễ theo NFR-3; không hiển thị thì mọi lệch số đều trở thành nghi vấn về tính đúng đắn.
2. **Mỗi chỉ số kèm mô tả quy tắc tính** và những gì bị loại trừ — kể cả đánh dấu chỉ số nào là ước lượng nếu dùng `count_distinct_approx` (§5.3).
3. **Xuất Excel ở mọi bảng.**

### 6.4 Công cụ BI ngoài (tùy chọn, CHƯA BUILD — xem khối `ponytail:` ở §5.6 điểm chặn 2)

Nếu cần khả năng tự khám phá dữ liệu, có hai đường và **phải chọn đúng một** cho mỗi nhóm người dùng:

| Đường | Kết nối | Phân quyền |
|---|---|---|
| Postgres trực tiếp | user ∈ `app_reader`, trỏ vào schema `core` | RLS, cần `set local` |
| SQL API của Cube | JWT có `branchScope` | `queryRewrite` |

Đường thứ hai dùng chung định nghĩa chỉ số với web app; đường thứ nhất không.

**Ràng buộc giấy phép:** các công cụ BI mã nguồn mở phổ biến cấp phép AGPL, thường thiếu row-level security và SSO ở bản miễn phí, và yêu cầu giữ nguyên nhận diện thương hiệu trên nội dung nhúng. Thiếu RLS ở tầng ứng dụng không phải vấn đề với kiến trúc này vì RLS nằm ở Postgres — nhưng **`xdos rls verify` phải phủ luôn các user của công cụ đó**, vì đó là một đường không đi qua web app.

Không sửa mã nguồn công cụ BI: chạy bản build gốc thì nghĩa vụ AGPL chủ yếu là công bố nguồn vốn đã công khai. *(Ghi chú kỹ thuật, không phải tư vấn pháp lý.)*

---

## 7. Triển khai

### 7.1 Một triển khai một stack

```yaml
# docker-compose.yml
services:
  postgres:   # raw + stg + core        — expose, KHÔNG ports
  dbt:        # container ephemeral, cron gọi
  xdos:       # binary Go: etl + xác thực + ký JWT
  cube:       # lớp ngữ nghĩa            — expose, KHÔNG ports
  cube-store: # queue + cache driver + lưu pre-aggregation — BẮT BUỘC, không phải tùy chọn
  caddy:      # TLS + file tĩnh SPA + proxy /api/* và /cubejs-api/*
```

Chỉ Caddy nằm ở biên. Dùng `expose` thay vì `ports` cho mọi dịch vụ khác.

`cube-store` không phải một tối ưu hóa bỏ đi được khi dữ liệu còn nhỏ: với `CUBEJS_DEV_MODE=false`, Cube không phục vụ được truy vấn nào nếu thiếu nó (§5.3). Bản nguồn mở lại không replicate được — một node là cả cụm, và mất nó thì đường pre-aggregation biến mất cho tới khi dựng lại xong (§10). Điều đó **không** đổi hướng dẫn "không backup Cube Store" ở §8: thứ đúng phải đo là thời gian dựng lại, vì nó là độ dài cửa sổ vi phạm NFR-2.

Sáu container, **yêu cầu tối thiểu 8GB RAM**, và một lưu ý về CPU:

**Image Cube Store mặc định cần CPU từ 2013 trở đi.** Bản build thường nhắm x86-64-v3 (AVX2, BMI1/2) — dịch ngược binary thấy hàng nghìn lệnh `tzcnt`, `vpbroadcastq`, `vperm2i128`. Trên CPU cũ hơn, ví dụ Xeon E5-2690 (Sandy Bridge, chỉ có AVX), tiến trình chết bằng lệnh không hợp lệ (exit 132) **trước khi ghi được một dòng log nào**, và không có Cube Store thì Cube không phục vụ truy vấn nào — kể cả ở dev mode, kể cả khi không khai pre-aggregation nào.

**Nhưng đó không phải ngõ cụt:** Cube phát hành biến thể `-non-avx` theo từng phiên bản, ví dụ `cubejs/cubestore:v1.7.36-non-avx`. Bản này chạy tốt trên chính con Xeon nói trên, và toàn bộ stack production (`CUBEJS_DEV_MODE=false`) đã được kiểm chứng trên đó. Lưu ý biến thể gắn theo số hiệu phiên bản — `latest-non-avx` **không tồn tại** — nên nó phải khớp phiên bản Cube đang ghim.

Kiểm bằng `grep -o avx2 /proc/cpuinfo`: có thì dùng image thường, không có thì đổi sang biến thể `-non-avx` cùng phiên bản.

| Thành phần | RAM thực tế |
|---|---|
| Postgres | 1–2 GB |
| Cube (Node) | 0.5–1 GB |
| Cube Store (Rust) | 0.5–1 GB |
| xdos (Go, image `scratch` ~20MB) | < 100 MB |
| dbt (chỉ khi chạy) | 0.3–0.5 GB |
| Caddy | < 50 MB |

4GB chạy được nhưng chạm trần khi `dbt build` trùng giờ Cube làm mới pre-aggregation.

Frontend không tốn container: một thư mục bind-mount vào Caddy (§6.2).

Giữ Caddy làm reverse proxy dù Go tự phục vụ HTTPS được — cấp phát và gia hạn chứng chỉ là chỗ không nên tự làm, và đằng nào cũng cần định tuyến ba đường.

**Không multi-tenant chung một database** ở quy mô dưới 20 triển khai: cách ly rủi ro khi cấu hình khác nhau, đổi lại phải có deploy tự động.

**Không dùng Kubernetes.** Một triển khai một máy chủ; K8s ở quy mô này chỉ thêm một hệ thống nữa để hỏng.

### 7.2 Hai repo

**`xdos`** — backend.

```
xdos/
  cmd/xdos/main.go        # etl | serve | source validate | dbt gen | rls verify — chỉ CLI và khởi tạo
  internal/
    api/                  # mọi handler http: đăng nhập, token, prefs, assistant, console (25/09/2026)
    source/
      source.go
      registry.go
      conformance.go
      decl/               # trình thông dịch source.yml
      <erp>/
        <erp>.go
        <erp>_test.go
        testdata/         # response thật đã ghi lại
    httpx/                # retry, rate limit, auth — dùng chung cho nguồn REST
    ingest/               # vòng lặp phân trang, watermark, sync_log
    auth/                 # cookie ký, ký JWT cho Cube
    rls/                  # xdos rls verify (--env, --db, --cube)
    db/schema.sql         # role nhóm app_reader, cube_reader
  dbt/                    # stg + core, macros/branch_rls.sql
  cube/
    model/cubes/          # sales.yml, customers.yml, inventory.yml...
    scope.js              # queryRewrite, contextToAppId, SCOPED_CUBES
    cube.js               # chỉ hai hook — xem dưới
  deploy/Caddyfile
  tenants/
    <tên>/                # mọi thứ của một nguồn, một chỗ (18/09/2026)
      .env                # bí mật, không commit
      source.yml
      testdata/           # phản hồi ghi lại, đã ẩn danh — bộ sinh và test đọc
      models/staging/     # stg_*.sql viết tay, generated/ do bộ sinh ghi
      seeds/              # cfg_*.csv, *_opening.csv
  deploy.sh
```

**`xdos-web`** — frontend. React + Vite, gọi Cube API. Không biết gì về Postgres, dbt, hay Go.

Cube schema nằm ở repo backend chứ không phải frontend, vì nó là **mô hình hóa dữ liệu** — cùng họ với dbt, và sửa nó đòi hỏi hiểu biết về `core.*`.

### 7.3 Quy trình phát hành

1. CI ở repo `xdos` build image `xdos:<semver>`; **cube schema đi kèm image đó** vì hai thứ luôn phải khớp nhau.
2. CI ở repo `xdos-web` build tarball `web-<semver>.tar.gz`.
3. Triển khai từng instance một, không đồng loạt.
4. Giữ image và tarball cũ để rollback được — độc lập với nhau.
5. Migration Postgres chỉ đi tiến, không viết migration lùi.

Thứ tự khi cả hai cùng đổi: **backend trước, frontend sau.** Cube schema mới phải phục vụ được frontend cũ (quy tắc chỉ-thêm ở §6.2), nên deploy backend trước luôn an toàn; ngược lại thì không.

Rollback frontend không chạm vào backend: giải nén lại tarball cũ, `caddy reload`.

**Sau mỗi lần deploy backend, chạy `xdos rls verify` trước khi coi là hoàn tất** — đổi cube schema là chỗ dễ thêm cube fact mới mà quên `SCOPED_CUBES` nhất.

---

## 8. Vận hành

| Hạng mục | Phương án | Ghi chú |
|---|---|---|
| Lịch chạy | cron gọi `xdos etl` → `dbt build` → `xdos rls verify` | Đủ cho quy mô hiện tại |
| Lần chạy người vận hành bấm | cron mỗi phút gọi `xdos etl --claim`, bọc `flock` | Api không tự khởi động lần chạy nào; nó để lại một dòng trong `raw.run_request` và lịch này nhặt (§3.4). Hàng đợi rỗng thì thoát trong khoảng một giây và không in gì |
| Làm mới pre-aggregation | Cube tự lo theo `refresh_key`; không cắm vào cron | Hai lịch song song sẽ lệch nhau |
| Cảnh báo | Kênh nội bộ của đội vận hành | |
| Giám sát uptime | Kiểm cả `/api/meta` lẫn `/cubejs-api/v1/meta` | |
| Giám sát độ tươi dữ liệu | `sync_log`; job kiểm `max(fetched_at)` | Cảnh báo khi vượt ngưỡng NFR-3 |
| Chất lượng dữ liệu | `dbt build` fail ⇒ exit code khác 0 ⇒ cảnh báo | |
| Phân quyền | `xdos rls verify` sau mỗi lần dựng bảng (§5.6) | Không bỏ qua — hai đường, cả hai hỏng im lặng |
| Truy vấn không trúng pre-agg | Đọc log Cube, bổ sung pre-aggregation | Soi định kỳ và mỗi khi thêm cube |
| Sao lưu | `pg_dump` hằng ngày ra ngoài container, giữ 30 bản | Ưu tiên `raw.records`. **Không sao lưu Cube Store** |

Chuyển sang một orchestrator (Dagster, Airflow) khi xuất hiện phụ thuộc chéo phức tạp: chạy dbt chỉ sau khi toàn bộ entity ingest xong, hoặc backfill nhiều tháng khi dữ liệu lịch sử thay đổi. Trước đó, một dòng cron rẻ hơn nhiều.

---

## 9. Kiểm chứng kiến trúc

### 9.1 Tự động, chạy trong CI

Hiện thực ở `.github/workflows/ci.yml` (16/09/2026), năm job: `go` (build, vet, gofmt, test — có Postgres nên test lưu trữ chạy chứ không skip), `cube` (test quy tắc truy vấn), `contract` (bốn cổng đọc file bên dưới, `rls verify` chạy trên `.env.example` — bản mẫu mọi triển khai xuất phát, nên chính nó phải qua), `dbt` (cả hai fixture dựng toàn bộ `core`), `image` (build hai image, không push). Mỗi job là đúng lệnh chạy trên máy phát triển; CI không biết gì về một triển khai.

| Kiểm tra | Lệnh | Bắt lỗi gì |
|---|---|---|
| Cấu hình nguồn hợp lệ | `xdos source validate` | Sai đường dẫn JSON, entity ngoài từ vựng, khối `fields` sai kiểu hay chứa biểu thức |
| Cả hai fixture dựng được | `SOURCE=fixture dbt build`, `SOURCE=fixture_ledger dbt build` | Toàn bộ `core` compile; cả hai cách dựng công nợ (§4.3) |
| Nguồn đủ điều kiện nhận | `xdos source conform --source <tên>` | Thiếu thực thể bắt buộc; `provides` lệch với model có thật (§9.3) |
| Model `stg` đúng hợp đồng cột | `dbt build` (contract enforced, §4.6) | Thiếu cột, thừa cột, lệch kiểu — trước khi `core` chạm tới |
| Model sinh ra khớp bản đã commit | `xdos dbt gen --check` | Ai đó sửa tay file sinh tự động, hoặc đổi cấu hình mà quên sinh lại |
| Test tuân thủ của mọi `Source` | `go test ./internal/source/...` | Implementation mới phá hợp đồng |
| Chất lượng dữ liệu | `dbt build` | §4.6 bốn lớp |

### 9.2 Tự động, chạy sau mỗi lần build

`xdos rls verify` — các kiểm tra liệt kê ở §5.6, chia ba nhóm `[env]`, `[db]`, `[cube]`. Không ghi số lượng ở đây: con số đó phải sửa mỗi lần thêm một kiểm tra, và lần quên đầu tiên biến nó thành sai.

### 9.3 Thủ công, khi thêm một hệ nguồn mới

**Cổng nhận nguồn (16/09/2026).** Trước khi viết một dòng nào: nguồn phải cung cấp được sáu yêu cầu bắt buộc ở §1.2 — `gl_entry`, `account`, `invoice_line`, `customer`, `cash_movement`, và phải thu dưới một trong hai dạng: `ar_document`, hoặc `gl_entry` + `ar_opening` — mỗi thực thể ở đúng grain hợp đồng. Bằng chứng là danh sách `provides` của nguồn trong `dbt_project.yml` chứa đủ sáu tên và `dbt build` dựng được sáu fact/dim tương ứng trên dữ liệu thật của nó. Không đủ thì không nhận, không "tạm dựng phần có rồi bổ sung sau": một cockpit không có lợi nhuận hay công nợ không phải là cockpit thiếu vài ô, nó là một sản phẩm khác. Lệnh kiểm là `xdos source conform --source <tên>`: đọc `dbt_project.yml` và thư mục staging của nguồn, không cần database, fail khi `provides` thiếu tên bắt buộc, chứa tên ngoài hợp đồng, hoặc lệch với những model thật sự có trong thư mục — dòng `provides` không có model thì `core` dừng ở một `ref`, model không có dòng `provides` thì dựng một bảng không ai đọc. Từ vựng và tập bắt buộc nằm trong `internal/contract`; một test giữ từ vựng khớp với thư mục `dbt/fixtures/fixture/models/staging/`.

Nguồn không phân bổ phiếu thu cho hóa đơn thì không có `ar_document` đúng nghĩa; công nợ đi đường dẫn xuất từ sổ cái (§4.3) với số dư đầu kỳ. Đầu kỳ bằng không phải được khai **tường minh** — `stg_ar_opening` là tập rỗng có lý do ghi trong file — chứ không phải để trống vì thiếu file; giá phải trả nếu sai ghi ở `docs/business-rules.md`.

Đo bằng `git diff`. Tiêu chí là NFR-4.

| Loại thay đổi | Đường dẫn | Chấp nhận? |
|---|---|---|
| Thêm file mới | `tenants/<tên>/` — `source.yml`, `.env`, `testdata/`, `seeds/`, `macros/`, `models/staging/`, `models/staging/generated/` | Có — mọi thứ của một nguồn ở một chỗ; `staging/` là lớp thích nghi, và là chỗ duy nhất của nó |
| Thêm một từ | `internal/source/source.go` → từ vựng entity của collector | Có — khi hệ nguồn giữ một thực thể thành bảng riêng mà từ vựng chưa có tên (`warehouse`, 18/09/2026); một từ, không phải một nhánh |
| Thêm thư mục mới | `internal/source/<erp mới>/` | Có — khi nguồn không vừa khuôn khai báo |
| Thêm một dòng | `internal/source/registry.go` | Có — đúng một dòng đăng ký |
| Thêm một entry | `cube/scope.js` → `SCOPED_CUBES`, `SNAPSHOT_CUBES` | Có — khi thêm cube fact mới; và cube fact mới chỉ có khi `core` có fact mới, tức khi cockpit có tile mới |
| Biến đổi payload trong `internal/source/<erp>/` hoặc `decl` | bất kỳ | **Không** — lớp thích nghi ở dbt (§4.5); collector chỉ chép |
| Sửa file đã có | `internal/ingest/`, `internal/source/source.go`, `internal/httpx/` | **Không** |
| Sửa file đã có | `dbt/models/core/`, `cube/model/` | **Không** |
| Thêm nhánh `if tenant == ...` | ở đâu cũng vậy | **Không** |

Phân biệt **thêm mới** với **sửa file đã có** là điểm mấu chốt: thêm một implementation `Source` mới là hợp đồng đang hoạt động đúng thiết kế; sửa `internal/ingest` nghĩa là hợp đồng đặt sai chỗ.

`cube/model/` và `dbt/models/core/` cùng nằm ở ô "Không" vì cùng một lý do: nếu một triển khai cần measure định nghĩa khác, khác biệt đó thuộc về `cfg_*` và `core`, không phải một cube riêng.

Rơi vào ô "Không" thì sửa ngay — mỗi triển khai nhận thêm khi tầng cấu hình còn hở là một bản fork ngầm phải bảo trì mãi mãi.

---

## 10. Chế độ hỏng đã biết

Bảng này liệt kê những lỗi **hỏng im lặng** — hệ thống vẫn chạy, build vẫn xanh, nhưng dữ liệu sai hoặc bị rò. Mỗi dòng có một cơ chế phát hiện tương ứng.

| Chế độ hỏng | Biểu hiện | Cơ chế chặn / phát hiện |
|---|---|---|
| Role sai nhóm: `cube_user` ∈ `app_reader` | Cube nhận 0 dòng, giao diện toàn số 0 | Hai role nhóm tách bạch; `rls verify` kiểm "cube_user đọc CÓ dòng" (§5.6) |
| Role thuộc cả hai nhóm | `cube_full` vô hiệu hóa `branch_scope`, mất phân quyền đường BI | `rls verify` kiểm "không role nào thuộc cả hai" |
| `CUBEJS_DEV_MODE=true` | Bỏ qua xác thực JWT hoàn toàn | `rls verify --env` (§5.3) |
| Publish cổng Cube ra host | Gọi thẳng Cube, đi vòng qua Caddy | `rls verify --env` |
| Dùng credential dbt cho công cụ ngoài | Chủ sở hữu bảng vượt RLS | `rls verify` kiểm "user công cụ không sở hữu bảng" (§5.6 điểm chặn 4) |
| Thêm cube fact mà quên `SCOPED_CUBES` | Cube mới không bị lọc phạm vi | `rls verify --cube` qua quy ước `sql_table` khớp `core.fact_%` |
| `queryRewrite` bỏ sót `timeDimensions` | Rò dữ liệu qua số tổng hợp có join | `collectMembers` quét đủ; test trong `rls verify --cube` |
| Join giữa hai cube `core.fact_*` | Measure nhân lên theo số dòng của cube kia — một đơn hàng hai lần giao trả doanh thu gấp đôi, HTTP 200, không cảnh báo | Cube fact chỉ join tới cube chiều; `queryRewrite` chỉ chèn filter cho cube truy vấn đã chạm tới, vì chèn cho cube vắng mặt cũng tạo ra đúng cái join này (§12.4) |
| Cache `stale-if-slow` phục vụ số cũ trong lúc làm mới nền | Giao diện hiển thị số trước khi dữ liệu đổi, không có dấu hiệu nào phân biệt | Độ tươi trên giao diện lấy từ `/api/meta`, **không bao giờ** suy ra từ việc Cube đã trả lời (§6.3, NFR-3) |
| Thiếu `post_hook` khi thêm bảng fact | RLS biến mất sau build đầu tiên | Macro `branch_rls` dùng chung; `rls verify --db` |
| Quên `set local` ở một đường truy vấn | Với policy fail-open: rò toàn bộ | Policy fail-closed ⇒ 0 dòng, lỗi lộ ra ngay (§5.6) |
| `stg` không khử trùng | Fan-out ở join, số liệu nhân lên | Test `unique` trên khóa mọi model `stg` (§4.6) |
| Chứng từ bị xóa ở nguồn ở lại trong fact | Doanh thu cao hơn thực tế mãi mãi; nguồn không phát tombstone nên không có gì báo | `stg` chỉ lấy bản ghi lần quét đầy đủ thành công gần nhất còn thấy (§4.3); dựng lại fact **không** đủ |
| Một lần quét thiếu bị coi là đầy đủ | Chứng từ còn sống rụng khỏi model hàng loạt, đúng theo cơ chế chống xóa ở trên | `status = 'ok'` trong `sync_log`, và mọi lần chạy đều quét đủ kỳ (§3.5). Thêm chế độ cửa sổ hẹp thì phải phân biệt được hai loại **trước** khi thêm |
| `do nothing` thay vì `do update` | Trạng thái quay vòng làm `stg` lấy bản ghi cũ | §3.5; không có test tự động — phải giữ đúng thiết kế |
| `jsonb_array_elements` không bọc | Một bản ghi `"lines": null` làm sập cả build | `jsonb_typeof` (§4.3); lỗi này *không* im lặng, build đỏ |
| `cross join` với cấu hình rỗng | Bảng fact rỗng hoàn toàn, build vẫn xanh | CTE `coalesce` + `assert_core_not_empty` (§4.3, §4.6) |
| Pre-agg thiếu chiều phân quyền | Chỉ người dùng bị giới hạn phạm vi thấy chậm | Luật 2 §5.7; `rls verify` kiểm |
| Mất dữ liệu Cube Store rồi dựng lại | Ở `CUBEJS_DEV_MODE=false` truy vấn **không** rơi xuống Postgres — cube có pre-agg chưa dựng trả HTTP 400 cho tới khi có refresh worker (cần `scheduledRefreshContexts`) hoặc `CUBEJS_PRE_AGGREGATIONS_BUILDER=true` dựng nó. Chưa khai báo pre-agg thì mất Cube Store chỉ tốn thời gian khởi động lại container | Lỗi ồn ào, không âm thầm; giám sát uptime ở §8 bắt được. Khi Cube Store chết, truy vấn treo gần hai phút rồi mới trả 500 |
| `count_distinct` không trúng rollup | Truy vấn quét cả bảng fact, vi phạm NFR-2 | Không đặt chỉ số này trên view mặc định (§5.3) |
| Nhân đôi quy đổi tiền tệ với `cogs_amount` | Biên gộp âm ở mọi bản ghi ngoại tệ | Giá vốn ở nội tệ, dòng nhân đã bỏ (§4.3); test `accepted_values` trên `currency` |
| Biên gộp trừ trên hai tập dòng khác nhau | Giá vốn chưa ghi ⇒ `sum` bỏ qua `null` ⇒ biên gộp cao giả, cao nhất ở kỳ gần nhất mà người ta nhìn nhiều nhất | `cogs_amount` là `null` chứ không phải `0` (§4.3); `gross_margin` trừ trên `net_revenue_costed`, và `uncosted_revenue` để phần bỏ ra không bị giấu (§5.3) |
| `COPY` + `on conflict` với khóa trùng trong lô | Backfill thất bại | `distinct on` trong temp table (§3.5) |
| Đổi tên measure | Frontend ở repo khác vỡ | Quy tắc chỉ-thêm + `SchemaContract` (§6.2) |
| Cube snapshot bị `sum` qua nhiều cuối tháng | Số dư tiền một năm bằng mười hai lần tiền, tuổi nợ và tồn kho cũng vậy, HTTP 200 | `SNAPSHOT_CUBES` trong `queryRewrite` từ chối truy vấn không ghim một mốc hoặc không chia theo `day`/`month` (§5.3); `rls verify --cube` kiểm qua quy ước `sql_table` khớp `core.fact_%_balance` / `_snapshot` |
| Thêm cube snapshot mà quên `SNAPSHOT_CUBES` | Như trên, cho đúng cube mới | `rls verify --cube`, cùng cơ chế với `SCOPED_CUBES` |
| Công nợ dẫn xuất từ sổ cái mà không có số dư đầu kỳ | Khoản thu sau ngày bắt đầu lịch sử gán cho hóa đơn còn giữ; đã trả cao giả, quá hạn thấp giả | Đường dẫn xuất chỉ bật khi `provided('gl_entry', 'ar_opening')` (§4.3); `assert_ar_open_matches_ledger` giữ tổng mở theo khách hàng bằng sổ cái |

Bốn chế độ hỏng **không** có cơ chế tự động, phải giữ bằng kỷ luật:

- **Logic nghiệp vụ rải ra cả dbt lẫn Cube.** Phép thử ở §5.2; rà lại cube schema mỗi khi thêm cube.
- **Tỷ số bắc qua hai fact tính lệch công thức trong hợp đồng.** DSO, DPO, DIO, mức đạt kế hoạch do giao diện chia (§5.3); không có gì kiểm được frontend chia đúng cửa sổ. Mỗi ô hiển thị phải ghi công thức bên cạnh (§6.3 điểm 2), để sai lệch nhìn thấy được bằng mắt.
- **Cấu hình phình dần thành ngôn ngữ lập trình trong YAML.** `apply` là danh sách trắng cố định (§4.5); muốn thêm biểu thức tùy ý thì viết `stg` tay thay vì mở rộng cú pháp.
- **`do update set fetched_at` bị đổi ngược về `do nothing`** trong một lần tối ưu hóa sau này.

---

## 11. Quyết định kiến trúc

Bảng này chỉ giữ những quyết định **không có chỗ nào khác để giải thích**. Quyết định nào đã được biện hộ ngay tại chỗ nó được dùng thì nằm ở đó, không nhân bản về đây — hai bản sao của cùng một lý do là hai chỗ phải sửa khi lý do thay đổi, và chỉ một chỗ sẽ được sửa.

| Quyết định | Phương án bị loại | Lý do |
|---|---|---|
| PostgreSQL làm kho phân tích | Warehouse riêng (Snowflake, BigQuery) | Quy mô dữ liệu chưa cần; ràng buộc dữ liệu phải nằm trong hạ tầng tự quản |
| Lớp ngữ nghĩa (Cube) thay bảng rollup dựng sẵn | dbt dựng sẵn mọi rollup | Rollup dựng sẵn chỉ hoạt động khi liệt kê trước được mọi tổ hợp chiều. Không liệt kê được với các miền ở §1.2, và cố liệt kê sẽ sinh hàng chục bảng gần trùng nhau — mỗi bảng là một chỗ để định nghĩa chỉ số lệch đi |
| Interface `Source` từ đầu | Viết cứng cho nguồn đầu tiên, trích interface sau | Nhiều hệ nguồn là yêu cầu đã biết, không phải suy đoán |
| `Cursor` là chuỗi mờ | Kiểu phân trang có cấu trúc | Một hợp đồng phủ được năm kiểu phân trang |
| Registry là map tường minh | `init()` + blank import | Grep một lệnh ra hết nguồn đang có; không phụ thuộc thứ tự import |
| Quy ước cube fact = `sql_table` khớp `core.fact_%` | Danh sách thủ công thứ hai | Cho phép kiểm tự động mà không có hai danh sách phải giữ đồng bộ |
| dbt-core | SQLMesh | Lợi thế chính của SQLMesh là tiết kiệm compute warehouse — không áp dụng khi self-host Postgres |
| Bảng `auth.preferences` một dòng mỗi (tài khoản, khoá) | Một cột `jsonb` trên `auth.users` | Ghi theo khoá nên hai trang mở cùng lúc không ghi đè nhau; xoá tài khoản kéo theo cấu hình qua khoá ngoại |
| ETL tự viết | Airbyte, Meltano | Mỗi triển khai một hệ ERP nội địa hoặc bản dựng riêng; không công cụ nào có connector sẵn. Phần phải tự viết là như nhau, nhưng không phải vận hành thêm một platform |

---

## 12. Cổng kiểm chứng trước khi hiện thực hóa

Năm việc dưới đây phải hoàn tất trước khi viết mã tương ứng. Mỗi việc chặn một quyết định thiết kế mà tài liệu này đang giả định. Mục 1 và 5 phải làm lại cho mỗi hệ nguồn mới.

**1. Đọc một bản dump dữ liệu thật từ hệ nguồn.** — **LÀM CHO MỖI NGUỒN.**
Chặn: toàn bộ §4.3. Không thiết kế model dựa trên tài liệu API.

Tài liệu API của nhà cung cấp không thay được payload thật: chỗ hai bên khác nhau thường sinh ra số tiền sai mà không ai thấy. Ba hệ quả đã được chốt vào thiết kế ở §3.5, §4.3 và §5.3: quét lại cả kỳ khi nguồn không có mốc sửa, suy ra chứng từ bị xóa từ lần quét thành công gần nhất, và `cogs_amount` là `null` khi giá vốn chưa được ghi.

- Có bản ghi ngoại tệ không?
- **Giá vốn đã ở nội tệ hay ở ngoại tệ như `netAmount`?** Nếu đã ở nội tệ thì phải bỏ `* fx_rate`.
- Hệ nguồn có trả về bản ghi đã xóa (tombstone) không?
- Một chứng từ đi qua bao nhiêu trạng thái, và **có quay vòng về trạng thái cũ không?**
- Dòng hàng nằm lồng trong payload header hay là endpoint riêng?

**2. Đối chiếu schema `source.yml` với một hệ nguồn thứ hai.** — **ĐÃ ĐÓNG.**
Hai kết luận đổi cách đọc §3.4: đổi token nhiều bước là ca thường chứ không phải ca lạ, và `window` phải tách khỏi `incremental`.

Chặn: §3.4 và §4.5. Schema cấu hình thiết kế từ một mẫu duy nhất gần như chắc chắn thiếu. Thử viết `source.yml` cho hệ nguồn thứ hai trên giấy và xem nó vỡ ở đâu.

- Kiểu phân trang có nằm trong bốn kiểu ở §3.4 không?
- Xác thực một bước hay nhiều bước?
- Dòng hàng lồng trong header hay endpoint riêng?

**3. Xác minh giấy phép và tính năng của Cube.** — **ĐÃ ĐÓNG.**
Cả `queryRewrite`, `contextToAppId` và pre-aggregation + Cube Store đều còn trong Cube Core, Apache 2.0. §5 không phải thiết kế lại. Ba hệ quả kèm theo: [`docs/cube-behaviour.md`](docs/cube-behaviour.md).

**4. Thử nghiệm hành vi `queryRewrite` trên phiên bản Cube đã ghim.** — **ĐÃ ĐÓNG** trên `cubejs/cube:v1.7.36`.
Kết luận: **chèn filter theo `touched`**. Chèn cho cube không tham gia truy vấn không báo lỗi và cũng không bị bỏ qua — Cube kéo cube đó vào bằng `LEFT JOIN` và nhân measure lên. Các hành vi đã xác nhận: [`docs/cube-behaviour.md`](docs/cube-behaviour.md).

**5. Chốt quy tắc nghiệp vụ vào văn bản.**
Chặn: `cfg_status_map`, `cfg_metric_rule`, `cfg_calendar`.

- Trạng thái nào tính vào doanh thu
- Ngày ghi nhận: ngày chứng từ hay ngày giao
- Cách xử lý hàng trả
- Phương pháp tính giá vốn
- **Chỉ số đếm nào phải chính xác tuyệt đối** — quyết định cách xử lý `count_distinct` ở §5.3