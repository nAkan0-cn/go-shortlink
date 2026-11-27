# go-shortlink

短链接服务（学习项目）。从 `go-ladder/2026-11-26-pass` 迁出来，分成 handler / service / repository 三层。

## 这一步（2026-11-27）：迁移＋三层分层

功能和阶梯第 6 级一样（去掉 `/echo`），只是把代码拆进三个包。**这不是闭卷题，可以开着自己的 `go-ladder/2026-11-26-pass/main.go` 照着搬。** 还用标准库 `net/http`；Gin、配置、Redis 是后面几步。

- 开始时间写在 `internal/repository/repository.go` 开头的注释里，结束时间写在 `cmd/server/main.go` 开头。
- 每做完一步跑这一步的测试，全部 PASS 后告诉 AI，AI 读文件检查，再做下一步。

### 第 0 步：准备（本人在 CMD 里执行）

```cmd
cd /d "C:\Users\Zhang\go\src\go-shortlink"
```

```cmd
git init -b main
```

```cmd
go mod init github.com/nAkan0-cn/go-shortlink
```

```cmd
go get github.com/go-sql-driver/mysql@v1.10.2
```

### 目录（谁写哪个文件）

```
go-shortlink/
├── go.mod                        ← 第 0 步生成
├── README.md                     ← AI 写
├── .gitignore                    ← AI 写
├── cmd/server/main.go            ← 你写（第 4 步）
└── internal/
    ├── repository/
    │   ├── repository.go         ← 你写（第 1 步）
    │   └── repository_test.go    ← AI 写，不要改
    ├── service/
    │   ├── service.go            ← 你写（第 2 步）
    │   └── service_test.go       ← AI 写，不要改
    └── handler/
        ├── handler.go            ← 你写（第 3 步）
        └── handler_test.go       ← AI 写，不要改
```

### 分层：每层只做自己的事，只调用下一层

请求的方向：handler → service → repository → MySQL。

| 层 | 管什么 | 不管什么 | 只认识 | 测试会检查它**不能** import |
|---|---|---|---|---|
| handler | HTTP：解析 JSON、调 service、把结果和错误变成状态码＋JSON | SQL、业务规则 | service | `database/sql`、mysql 驱动、repository |
| service | 业务规则：去首尾空格、不能为空、随机短码＋撞了重试；把 repository 的错误翻译成自己的错误 | HTTP、SQL | repository | `net/http`、`database/sql`、mysql 驱动、handler |
| repository | MySQL：建表、插入、查询；把 MySQL 的错误翻译成自己的错误 | HTTP、业务规则 | `database/sql`、mysql 驱动 | `net/http`、service、handler |

### 所有包通用

- 文件第一行的包名＝目录名：`package repository` / `package service` / `package handler`；`cmd/server/main.go` 是 `package main`。
- **一个包不 import 它自己**：在 repository 包里，直接写 `NewLinkRepo`、`ErrNotFound` 就能用，不加前缀。
- 要用**本项目里别的包**时才 import，写完整路径：service 要用 repository，就在 service.go 里 import `"github.com/nAkan0-cn/go-shortlink/internal/repository"`，用的时候写 `repository.NewLinkRepo(...)`、`repository.ErrDuplicate`。谁 import 谁：service → repository；handler → service；main → 三个都要。
- **大写开头**的名字别的包才能用。下面列出来的名字（包括大小写、参数和返回值）测试会直接用，**一个字都不能改**；没列出来的辅助函数随你起名，用小写。
- 有 `ctx` 参数的方法，碰数据库都要用带 Context 的写法（`ExecContext`、`QueryRowContext`），把传进来的 ctx 原样传下去。测试会传一个**已经取消的 ctx**，想要拿到 `context.Canceled`。
- 哨兵错误每个都单独 `errors.New`，不能是同一个。
- 不读取、不打印 DSN（环境变量 `GO_LEARNING_DSN`）。

### 第 1 步：repository（`internal/repository/repository.go`）

```go
package repository

var (
	ErrDuplicate = errors.New("duplicate code") // 短码已存在（MySQL 1062）
	ErrNotFound  = errors.New("link not found") // 查不到（sql.ErrNoRows）
)

type LinkRepo struct {
	db *sql.DB
}

func NewLinkRepo(db *sql.DB) *LinkRepo
func (r *LinkRepo) CreateTable(ctx context.Context) error
func (r *LinkRepo) Insert(ctx context.Context, code, url string) (int64, error)
func (r *LinkRepo) FindURL(ctx context.Context, code string) (string, error)
```

- **NewLinkRepo**：把 db 存进结构体，返回指针。
- **CreateTable**：`CREATE TABLE IF NOT EXISTS links (...)`，重复调用不报错。表名是 **`links`**。四列：
  - `id BIGINT PRIMARY KEY AUTO_INCREMENT`
  - `code VARCHAR(16) NOT NULL UNIQUE`（测试会查 code 上有没有唯一索引）
  - `url VARCHAR(2048) NOT NULL`
  - `created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP`
- **Insert**：插入一行，返回自增 id。
  - 1062（短码重复）→ 返回能被 `errors.Is(err, ErrDuplicate)` 认出来的错误（直接 `return 0, ErrDuplicate` 就行）。
  - 其他错误原样返回（或用 `%w` 包一层），不能变成 ErrDuplicate。
  - 判断 1062 用你阶梯里的 isDuplicate（`errors.As` ＋ `*mysql.MySQLError`），搬进这个包，小写。
- **FindURL**：按 code 查 url。
  - 查不到（`sql.ErrNoRows`）→ 返回 `""` 和能被 `errors.Is(err, ErrNotFound)` 认出来的错误。
  - 其他错误原样返回（或 `%w` 包一层），不能变成 ErrNotFound；出错时 url 返回 `""`。
- 这一层不做去空格、判空这些业务判断，原样存、原样查。

测试：

```cmd
go test -v -count=1 ./internal/repository
```

### 第 2 步：service（`internal/service/service.go`）

```go
package service

var (
	ErrEmptyField = errors.New("empty field")  // Create：code 或 url 去空格后为空
	ErrEmptyURL   = errors.New("empty url")    // Shorten：url 去空格后为空
	ErrCodeExists = errors.New("code exists")  // Create：短码已被占用
	ErrNotFound   = errors.New("not found")    // Resolve：查不到
	ErrNoFreeCode = errors.New("no free code") // Shorten：试满 maxTry 次都重复
)

const codeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

type Link struct {
	ID   int64
	Code string
	URL  string
}

type LinkService struct {
	repo   *repository.LinkRepo
	gen    func() (string, error) // 生成一个随机短码
	maxTry int                    // Shorten 最多试几次
}

func NewLinkService(repo *repository.LinkRepo) *LinkService
func (s *LinkService) Create(ctx context.Context, code, url string) (Link, error)
func (s *LinkService) Shorten(ctx context.Context, url string) (Link, error)
func (s *LinkService) Resolve(ctx context.Context, code string) (string, error)
func generateCode(n int) (string, error)
```

- 测试文件也在 `package service` 里，所以小写的 `repo`、`gen`、`maxTry`、`generateCode`、`codeChars` 测试也会直接用，名字不能改。测试会把 `s.gen`、`s.maxTry` 换成自己的值。
- **generateCode**：阶梯里的搬过来（crypto/rand ＋ `% len(codeChars)`），返回 n 位短码。
- **NewLinkService**：存下 repo；`gen` 设成"调用 generateCode(6)"的函数；`maxTry` 设成 5。
- **Create**：
  1. code、url 都去首尾空格；任一为空 → ErrEmptyField。**先判断，再碰数据库**：测试会用一个已经关闭的数据库检查，空字段时仍要拿到 ErrEmptyField。
  2. 调 `s.repo.Insert`。
  3. `repository.ErrDuplicate` → 返回 **ErrCodeExists**。要换成本包的哨兵，**不能用 `%w` 把下层的哨兵包进来**（测试会检查返回的错误不能再被认成 repository.ErrDuplicate）。
  4. 其他错误原样返回（或 `%w` 包一层），不能变成本包的任何一个哨兵。
  5. 成功返回 `Link{ID: id, Code: 去空格后的 code, URL: 去空格后的 url}`。
- **Shorten**（就是阶梯的 createWithRandomCode，只是 gen、maxTry 改成从 s 里拿）：
  1. url 去首尾空格；为空 → ErrEmptyURL（同样先判断，这时 gen 一次都不能调用）。
  2. 最多试 `s.maxTry` 次，每次：调 `s.gen()` 拿一个码 → gen 出错立刻返回这个错误（不重试）→ 调 `s.repo.Insert` → `repository.ErrDuplicate` 就换下一个 → 其他错误立刻返回（不重试，不能变成哨兵）→ 成功返回 `Link{ID, Code, URL: 去空格后的 url}`。
  3. 试满还没成功 → ErrNoFreeCode。gen 正好调用 `s.maxTry` 次，不多不少；不要写死 5。
- **Resolve**：调 `s.repo.FindURL`；`repository.ErrNotFound` → 返回本包的 **ErrNotFound**（同样不能用 `%w` 把下层哨兵包进来）和 `""`；其他错误原样返回，不能变成哨兵。
- 这一层不 import `net/http`、`database/sql`、mysql 驱动，不写 SQL。

测试：

```cmd
go test -v -count=1 ./internal/service
```

### 第 3 步：handler（`internal/handler/handler.go`）

**这一层只做三件事**：

1. 把请求里的 JSON 解析出来；
2. 调 service 的方法；
3. 把 service 返回的结果或错误，翻译成"状态码＋JSON"写进 w。

去空格、判空、插入数据库、查重复、重试，第 2 步已经在 service 里做了，**handler 里不要再写**。handler 也调不到 `h.svc.repo`（`repo` 是 service 包里的小写字段，出了 service 包就看不见），只能调 service 的三个大写方法：`Create`、`Shorten`、`Resolve`。

#### 3.1 文件里要有的东西（从上到下）

**① import**：`encoding/json`、`errors`、`log`、`net/http`，加上本项目的 `"github.com/nAkan0-cn/go-shortlink/internal/service"`。不 import repository、`database/sql`、mysql 驱动（测试会检查）。

**② 类型**：

```go
// 测试会用，名字不能改
type Handler struct {
	svc *service.LinkService
}

// 下面这些名字随你起（小写），字段名和 JSON 标签照着写
type createRequest struct { // POST /links 的请求体
	Code string `json:"code"`
	URL  string `json:"url"`
}

type shortenRequest struct { // POST /shorten 的请求体
	URL string `json:"url"`
}

type linkResponse struct { // POST /links 和 POST /shorten 成功时的正文
	Code string `json:"code"`
	ID   int64  `json:"id"`
}

type errorResponse struct { // 所有错误的正文
	Error string `json:"error"`
}

type healthResponse struct { // GET /health 的正文
	Status string `json:"status"`
}
```

**③ 辅助函数**（小写，名字随意）：

- `writeJSON(w, status, data)`：阶梯里的搬过来（先设 Content-Type，再 WriteHeader，再 Encode）。
- 建议再写一个 `writeError(w, status, code)`：里面就一句，用 writeJSON 写 `errorResponse{Error: code}`。这样每个错误分支一行就写完，不用像阶梯那样每次写四五行。

**④ New**（测试直接调用，名字不能改）：

```go
func New(svc *service.LinkService) *Handler
```

把 svc 存进 Handler，返回指针。和第 1 步的 NewLinkRepo 一样。

**⑤ 四个处理函数**：写成 Handler 的方法，名字小写、随你起，签名固定（没有返回值）。测试不直接调用它们，而是往 `Routes()` 返回的 ServeMux 发请求，间接走到它们。

```go
func (h *Handler) health(w http.ResponseWriter, r *http.Request)
func (h *Handler) createLink(w http.ResponseWriter, r *http.Request)
func (h *Handler) redirect(w http.ResponseWriter, r *http.Request)
func (h *Handler) shorten(w http.ResponseWriter, r *http.Request)
```

"给客户端的结果"不是用 return 返回的，而是**写进 w**；写完一个响应就 `return`（不带值），后面的代码不再执行。每个方法要做的事见 3.2。

**⑥ Routes**（测试直接调用，名字不能改）：

```go
func (h *Handler) Routes() *http.ServeMux
```

1. `mux := http.NewServeMux()`；
2. 登记四条（模式 → 方法）：

   | 模式 | 交给 |
   |---|---|
   | `"GET /health"` | `h.health` |
   | `"POST /links"` | `h.createLink` |
   | `"GET /s/{code}"` | `h.redirect` |
   | `"POST /shorten"` | `h.shorten` |

   写法：`mux.HandleFunc("POST /links", h.createLink)`。`h.createLink` 后面**不加括号**，意思是把这个方法当成处理函数交给 ServeMux，Go 会连 h 一起记住；有请求进来时，调用的就是 `h.createLink(w, r)`，方法里用 `h.svc` 调 service。
3. `return mux`。

#### 3.2 每个处理函数怎么写（按顺序）

**health（GET /health）**

1. 写 200，正文 `healthResponse{Status: "ok"}`。

就这一步。不用判断方法，不用读请求体。

**createLink（POST /links）**

1. 声明一个 `createRequest`，用 `json.NewDecoder(r.Body).Decode(&请求变量)` 解析。出错 → 400 `invalid_json`，return。
2. `link, err := h.svc.Create(r.Context(), 请求.Code, 请求.URL)`。不用自己去空格、判空，service 会做。
3. 按 err 分情况，每种写完响应就 return：
   - `errors.Is(err, service.ErrEmptyField)` → 400 `empty_field`
   - `errors.Is(err, service.ErrCodeExists)` → 409 `code_exists`
   - 其他（`err != nil`）→ 先 `log.Println(err)`（给自己看），再回 500 `internal_error`
4. 走到这里说明成功 → 201，正文 `linkResponse{Code: link.Code, ID: link.ID}`。

注意第 3 步的顺序：两个哨兵要写在 `err != nil` 前面，不然它们会先被当成"其他错误"回 500。

**redirect（GET /s/{code}）**

1. `code := r.PathValue("code")`，取路径里的短码。
2. `url, err := h.svc.Resolve(r.Context(), code)`。
3. 按 err 分情况：
   - `errors.Is(err, service.ErrNotFound)` → 404 `not_found`
   - 其他（`err != nil`）→ `log.Println(err)`，500 `internal_error`
4. 成功：先 `w.Header().Set("Location", url)`，再 `w.WriteHeader(http.StatusFound)`。不写正文。顺序不能反：WriteHeader 之后再设响应头就不生效了。

**shorten（POST /shorten）**

1. 声明一个 `shortenRequest`，Decode 解析。出错 → 400 `invalid_json`，return。
2. `link, err := h.svc.Shorten(r.Context(), 请求.URL)`。
3. 按 err 分情况：
   - `errors.Is(err, service.ErrEmptyURL)` → 400 `empty_url`
   - 其他（`err != nil`，包括 ErrNoFreeCode）→ `log.Println(err)`，500 `internal_error`
4. 成功 → 201，正文 `linkResponse{Code: link.Code, ID: link.ID}`。

#### 3.3 和通关时（`go-ladder/2026-11-26-pass`）的区别

| | 通关时 | 这次 |
|---|---|---|
| 依赖怎么带进来 | `createLinkHandler(db)`，用闭包带 db | Handler 的方法，用 `h.svc` |
| 方法不对 | 处理函数里自己判断，回 405＋JSON | **不判断**，交给 ServeMux 自己回 405 |
| 去空格、判空 | 在 handler 里做 | service 做了，handler 只看 ErrEmptyField / ErrEmptyURL |
| 怎么知道出了什么错 | `isDuplicate(err)`、`errors.Is(err, sql.ErrNoRows)` | `errors.Is(err, service.ErrCodeExists)` 这类 service 的哨兵 |
| 500 | 只回 internal_error | 先 `log.Println(err)`，再回 internal_error |
| 字段名 | `Url`、`Id` | `URL`、`ID`（JSON 标签还是小写 `url`、`id`） |
| /echo | 有 | 去掉了 |

状态码、错误码（`invalid_json`、`empty_field`、`code_exists`、`not_found`、`empty_url`、`internal_error`）、成功正文 `{"code":...,"id":...}` 都和通关时一样。

#### 3.4 测试会查的细节

- 错误正文**正好**是 `{"error":"..."}`，只有这一个字段；`/health` 正文正好 `{"status":"ok"}`；201 正文正好 `code`、`id` 两个字段。
- 所有 JSON 响应都有 `Content-Type: application/json`（用 writeJSON 写就自动有）。
- 方法不对（POST /health、GET /links、POST /s/abc、GET /shorten）→ 405；没登记的路径 → 404。这两个都是 ServeMux 自己回的，前提是登记时模式里写了方法（`"GET /health"`，不是 `"/health"`）。
- 500 的正文不能带错误原文（测试会查正文里不能有 "sql"、"closed"）。
- 302 的 Location 是去掉空格后的网址（service 存的就是去掉空格的）。

测试：

```cmd
go test -v -count=1 ./internal/handler
```

### 第 4 步：`cmd/server/main.go`

**这一步把三层串起来、启动服务。**

**① import**：`context`、`database/sql`、`errors`、`log`、`net/http`、`os`、`time`，加上本项目的三个包：

```go
"github.com/nAkan0-cn/go-shortlink/internal/handler"
"github.com/nAkan0-cn/go-shortlink/internal/repository"
"github.com/nAkan0-cn/go-shortlink/internal/service"
```

`sql.Open("mysql", ...)` 要用的 mysql 驱动，已经被 repository 包 import 了（它注册驱动），main 里不用再 import。

**② openDB**（阶梯里的搬过来）：

1. `os.Getenv("GO_LEARNING_DSN")`，空就返回一个错误；
2. `sql.Open("mysql", dsn)`，出错返回；
3. 3 秒超时的 ctx（`context.WithTimeout` ＋ `defer cancel()`），`db.PingContext(ctx)`；失败要先 `db.Close()` 再返回错误；
4. 成功返回 db。

**③ main**（每一步出错都 `log.Fatal(err)`：打印错误并以非 0 退出）：

1. `db, err := openDB()`；
2. `repo := repository.NewLinkRepo(db)`；
3. 3 秒超时的 ctx，`repo.CreateTable(ctx)`；
4. `svc := service.NewLinkService(repo)`；
5. `h := handler.New(svc)`；
6. `log.Println("listening on 127.0.0.1:8080")`；
7. `log.Fatal(http.ListenAndServe("127.0.0.1:8080", h.Routes()))`。

这一步没有自动测试，第 5 步手动检查。结束时间写在这个文件开头。

### 第 5 步：全部检查

```cmd
go mod tidy
```

```cmd
go vet ./...
```

```cmd
go test -count=1 ./...
```

```cmd
go run ./cmd/server
```

服务起来后，另开一个 CMD：

```cmd
curl -i http://127.0.0.1:8080/health
```

```cmd
curl -i -X POST http://127.0.0.1:8080/shorten -d "{\"url\":\"https://example.com\"}"
```

```cmd
curl -i http://127.0.0.1:8080/s/上一步返回的code
```

**完成标准**：`go vet ./...` 没有输出；三个包的测试全部 PASS、0 SKIP；三条 curl 的状态码分别是 200、201、302（302 的 Location 是 https://example.com）。

### 注意

- 只做完第 1 步时，`go vet ./...` 和 `go test ./...` 会因为 service、handler 的测试报 `undefined`，这是正常的。每一步只跑这一步的包，比如 `go vet ./internal/repository`。
- 测试会在库里建 `links` 表，插入的测试数据结束时自己删掉。
- 库里原来那张 `short_links` 是 11/01 的旧练习表（列名是 `original_url`），**不要动它**；这个项目用新表 `links`。

## 设计决策（面试会问）

- **为什么分三层**：换数据库、加 Redis 缓存只改 repository；换成 Gin 只改 handler；业务规则（判空、重试）放在 service，以后写单元测试不用起 HTTP。
- **为什么每层都翻译错误**：上层只认下一层的哨兵错误，不用知道 MySQL 1062、`sql.ErrNoRows` 这些细节；以后换存储，handler 一行都不用改。
- **为什么跳转用 302**：要统计点击，还要能改目标、能下线（见 `go-learning-notes/八股文档/网络-301与302.md`）。
- **下一步**：service 依赖的 repo 换成接口，用假的 repo 写不连数据库的单元测试；换 Gin；配置走环境变量。
