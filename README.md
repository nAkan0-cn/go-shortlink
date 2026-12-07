# go-shortlink

用 Go 实现的短链接服务：把长网址换成短码，访问短码时 302 跳转到原网址。支持自定义短码，也可以自动生成随机短码。

技术栈：Go、Gin、MySQL（database/sql + go-sql-driver/mysql）

## 接口

所有错误都返回 JSON：`{"error": "错误码"}`。

| 方法 | 路径 | 请求体 | 成功 | 失败 |
|---|---|---|---|---|
| POST | `/links` | `{"code": "abc", "url": "https://go.dev"}`（自定义短码） | 201 `{"code","id","url"}` | 400 `invalid_json` / `empty_field`；409 `code_exists`（短码已被占用）；500 `internal_error` |
| POST | `/shorten` | `{"url": "https://go.dev"}`（自动生成 6 位短码） | 201 `{"code","id","url"}` | 400 `invalid_json` / `empty_url`；500 `internal_error` |
| GET | `/s/{code}` | — | 302，`Location` 是原网址 | 404 `not_found`；500 `internal_error` |
| GET | `/health` | — | 200 `{"status":"ok"}` | — |
| 其他 | — | — | — | 路径不存在 404 `not_found`；方法不对 405 `method_not_allowed` |

## 目录结构

```
cmd/server/            启动：读配置、连数据库、建表、启动 HTTP 服务
internal/handler/      HTTP 层：Gin 路由、请求解析、错误码映射、访问日志中间件
internal/service/      业务层：参数检查、短码生成与冲突重试；只依赖 LinkStore 接口
internal/repository/   存储层：MySQL 读写，把驱动的错误翻译成本层错误
```

## 设计决策

- **三层分层，service 只依赖接口。** service 通过 `LinkStore` 接口（`Insert`、`FindURL`）访问存储，不直接依赖 MySQL：换存储实现不用改业务代码，单元测试用假存储，不用连数据库。
- **唯一索引判重，冲突就换码重试。** `code` 列加了 UNIQUE。自动生成短码时直接 INSERT，收到 MySQL 1062（重复键）就换一个码重试，最多 5 次。不用"先 SELECT 查一下有没有、没有再 INSERT"，因为两步之间有时间差，两个请求可能都查到"不存在"然后都插进去；判重交给数据库的唯一索引才可靠。
- **短码用 crypto/rand 生成。** `math/rand` 是普通伪随机，知道种子或状态就能推出后面的值，短码可能被猜出来；`crypto/rand` 是密码学安全的随机数。6 位、62 个字符，共约 568 亿种组合。
- **错误逐层翻译。** repository 用 `errors.As` 认出 `*mysql.MySQLError` 的 1062，翻译成 `ErrDuplicate`，查不到时把 `sql.ErrNoRows` 翻译成 `ErrNotFound`；service 用 `errors.Is` 判断后换成自己的错误；handler 再映射成 HTTP 状态码。每一层只认识下一层的错误，不认识驱动的细节。
- **统一的 JSON 错误响应。** 所有错误都经过 `writeError` 输出，格式一致；路径不存在、方法不对也通过 `NoRoute`、`NoMethod` 返回 JSON，而不是 Gin 默认的纯文本。
- **访问日志用中间件。** 每个请求的方法、路径、状态码、耗时由一个中间件统一打印，不用在每个处理函数里各写一遍，新加路由也不会漏。
- **配置走环境变量。** 启动时由 `loadConfig` 统一读取：换地址、端口只改环境变量再重启，不用改代码、重新编译。

## 运行

需要一个 MySQL 数据库。启动时会自动建表（`CREATE TABLE IF NOT EXISTS links`）。

| 环境变量 | 说明 |
|---|---|
| `GO_LEARNING_DSN` | 必填，MySQL 连接串，例如 `user:password@tcp(127.0.0.1:3306)/shortlink?parseTime=true` |
| `SHORTLINK_ADDR` | 选填，监听地址，默认 `127.0.0.1:8080` |

```bash
go run ./cmd/server
```

```bash
curl -X POST http://127.0.0.1:8080/shorten -d '{"url":"https://go.dev"}'
curl -i http://127.0.0.1:8080/s/<返回的 code>
```

## 测试

```bash
go test ./...
```

handler、service、cmd/server 的测试不连数据库；repository 的测试需要设置 `GO_LEARNING_DSN`，没设置时会跳过。测试用例由 AI 辅助编写，用参考实现和几个故意写错的版本核对过，确认能发现错误。

## 计划

- Redis 缓存（cache-aside）`GET /s/{code}`，并用 hey 压测缓存前后的对比
