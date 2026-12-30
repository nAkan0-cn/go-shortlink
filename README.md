# go-shortlink

用 Go 实现的短链接服务：把长网址换成短码，访问短码时 302 跳转到原网址。支持自定义短码，也可以自动生成随机短码。

技术栈：Go、Gin、MySQL（database/sql + go-sql-driver/mysql）、Redis（go-redis）

## 接口

所有错误都返回 JSON：`{"error": "错误码"}`。

| 方法 | 路径 | 请求体 | 成功 | 失败 |
|---|---|---|---|---|
| POST | `/links` | `{"code": "abc", "url": "https://go.dev"}`（自定义短码） | 201 `{"code","id","url"}` | 400 `invalid_json` / `empty_field`；409 `code_exists`（短码已被占用）；500 `internal_error` |
| POST | `/shorten` | `{"url": "https://go.dev"}`（自动生成 6 位短码） | 201 `{"code","id","url"}` | 400 `invalid_json` / `empty_url`；500 `internal_error` |
| GET | `/s/{code}` | — | 302，`Location` 是原网址；这条链接点击数 +1 | 404 `not_found`；500 `internal_error` |
| GET | `/stats/{code}` | — | 200 `{"code","clicks"}` | 404 `not_found`；500 `internal_error` |
| GET | `/health` | — | 200 `{"status":"ok"}` | — |
| 其他 | — | — | — | 路径不存在 404 `not_found`；方法不对 405 `method_not_allowed` |

## 目录结构

```
cmd/server/            启动：读配置、连数据库、建表、启动 HTTP 服务
internal/handler/      HTTP 层：Gin 路由、请求解析、错误码映射、访问日志中间件
internal/service/      业务层：参数检查、短码生成与冲突重试、跳转时计数；只依赖 LinkStore 接口
internal/cache/        缓存层：Redis cache-aside，包在 repository 外面，同样满足 LinkStore
internal/repository/   存储层：MySQL 读写，把驱动的错误翻译成本层错误
```

## 设计决策

- **三层分层，service 只依赖接口。** service 通过 `LinkStore` 接口（`Insert`、`FindURL`）访问存储，不直接依赖 MySQL：换存储实现不用改业务代码，单元测试用假存储，不用连数据库。
- **唯一索引判重，冲突就换码重试。** `code` 列加了 UNIQUE。自动生成短码时直接 INSERT，收到 MySQL 1062（重复键）就换一个码重试，最多 5 次。不用"先 SELECT 查一下有没有、没有再 INSERT"，因为两步之间有时间差，两个请求可能都查到"不存在"然后都插进去；判重交给数据库的唯一索引才可靠。
- **短码用 crypto/rand 生成。** `math/rand` 是普通伪随机，知道种子或状态就能推出后面的值，短码可能被猜出来；`crypto/rand` 是密码学安全的随机数。6 位、62 个字符，共约 568 亿种组合。
- **错误逐层翻译。** repository 用 `errors.As` 认出 `*mysql.MySQLError` 的 1062，翻译成 `ErrDuplicate`，查不到时把 `sql.ErrNoRows` 翻译成 `ErrNotFound`；service 用 `errors.Is` 判断后换成自己的错误；handler 再映射成 HTTP 状态码。每一层只认识下一层的错误，不认识驱动的细节。
- **统一的 JSON 错误响应。** 所有错误都经过 `writeError` 输出，格式一致；路径不存在、方法不对也通过 `NoRoute`、`NoMethod` 返回 JSON，而不是 Gin 默认的纯文本。
- **访问日志用中间件。** 每个请求的方法、路径、状态码、耗时由一个中间件统一打印，不用在每个处理函数里各写一遍，新加路由也不会漏。
- **Redis 缓存（cache-aside）挡住重复查询。** `GET /s/{code}` 先查 Redis，没命中再查 MySQL 并写回；过期时间 10 分钟再加 0～1 分钟随机，避免一大片 key 同时过期；查不到的短码也写一个空值（过期 1 分钟），避免不存在的短码每次都打到 MySQL。Redis 出错时只记日志、直接查 MySQL，读写超时设为 200ms，Redis 挂了服务照样可用。缓存层 `CachedStore` 和 repository 一样满足 `LinkStore`，service 不用改。
- **热门短码刚过期时只放一个请求去查数据库（防击穿）。** 没命中的请求按短码的哈希从 64 把锁里取一把，拿到锁先再查一次 Redis，没有才查 MySQL；命中的请求不拿锁，Redis 出错时也不排队。测试里 500 个请求同时查同一个短码，查库次数从 200 多次降到 1 次。
- **连接池参数按压测结果调整。** `database/sql` 默认最多只保留 2 个空闲连接：50 并发压测时，用完的连接大多被关掉、下一批又新建，到 MySQL 的 TIME_WAIT 堆到 2 万多个，还出现过一次建连失败导致的 500。调成 MaxOpenConns 50、MaxIdleConns 50、ConnMaxLifetime 5 分钟后，TIME_WAIT 降到十几个，没有再出现 500（数据见下面"压测"）。
- **点击计数先在 Redis 里攒，每 5 秒批量写回 MySQL。** 如果每次跳转都 `UPDATE links SET clicks = clicks + 1`，热门短码的大量 UPDATE 改的是同一行，只能排队等行锁、占着连接池里的连接，还会拖慢跳转。现在跳转时只在 Redis 里 `INCR` 这个短码的计数，再 `SADD` 把短码记进一个"待写回"集合，两条命令放在一个 Pipeline 里一次发出去；后台 goroutine 每 5 秒从集合里 `SPOP` 出短码，用 `GETSET key 0` 把攒的数取走并清零（一步完成，并发点击不会丢），再用一条 `UPDATE ... clicks = clicks + n` 写回。写回失败就把数加回 Redis、短码放回集合，下一轮再试；短码已经不存在就丢掉。`GET /stats/{code}` 返回 MySQL 里的数加上 Redis 里还没写回的数，所以统计不会落后。Redis 出错时降级成直接 UPDATE MySQL，计数失败只记日志，不影响跳转。本机 Redis 是 5.0，没有 6.2 才有的 `GETDEL`，所以用 `GETSET`。
- **配置走环境变量。** 启动时由 `loadConfig` 统一读取：换地址、端口只改环境变量再重启，不用改代码、重新编译。

## 运行

需要一个 MySQL 数据库；Redis 可选（连不上时不用缓存，点击计数也直接写 MySQL）。启动时会自动建表（`CREATE TABLE IF NOT EXISTS links`），旧表会补上 `clicks` 列。

| 环境变量 | 说明 |
|---|---|
| `GO_LEARNING_DSN` | 必填，MySQL 连接串，例如 `user:password@tcp(127.0.0.1:3306)/shortlink?parseTime=true` |
| `SHORTLINK_ADDR` | 选填，监听地址，默认 `127.0.0.1:8080` |
| `SHORTLINK_REDIS_ADDR` | 选填，Redis 地址，默认 `127.0.0.1:6379` |

```bash
go run ./cmd/server
```

```bash
curl -X POST http://127.0.0.1:8080/shorten -d '{"url":"https://go.dev"}'
curl -i http://127.0.0.1:8080/s/<返回的 code>
curl http://127.0.0.1:8080/stats/<返回的 code>
```

### 用 Docker 运行

不用在本机装 Go、MySQL、Redis：

```bash
cp .env.example .env      # 把里面的 MYSQL_ROOT_PASSWORD 改成自己的密码
docker compose up --build -d
```

`compose.yaml` 启动三个容器：服务（`app`）、MySQL 8.0、Redis 7。只有服务的 8080 端口映射到本机，MySQL 和 Redis 只在 compose 的网络里，服务用服务名 `mysql:3306`、`redis:6379` 连它们；MySQL 的数据存在 `mysql-data` 卷里，`docker compose down` 后再起来数据还在（`down -v` 会连卷一起删）。服务等 MySQL、Redis 的健康检查通过以后才启动。

- `Dockerfile` 是多阶段构建：第一阶段用 `golang:1.27-alpine` 编译（先复制 `go.mod`、`go.sum` 下载依赖，改代码时依赖那一层走缓存；`CGO_ENABLED=0` 编出静态程序），第二阶段只把可执行文件复制进 `alpine:3.22`，最终镜像约 80 MB。
- 容器里监听 `0.0.0.0:8080`：默认的 `127.0.0.1` 在容器里只代表容器自己，端口映射进来的请求进不去。
- 密码放在 `.env` 里（不提交），仓库里只有 `.env.example`。

## 测试

```bash
go test ./...
```

handler、service、cmd/server 的测试不连数据库；repository 的测试需要设置 `GO_LEARNING_DSN`，没设置时会跳过；cache 的测试连本机 Redis（第 15 号库，只用自己前缀下的 key），连不上时会跳过。测试用例由 AI 辅助编写，用参考实现和几个故意写错的版本核对过，确认能发现错误。

## 压测

本机（Windows，MySQL、Redis 和服务在同一台机器），`hey -n 20000 -c 50 -disable-redirects` 压 `GET /s/bench1`（在加点击计数之前测的）：

| 阶段 | 每秒请求数 | p99 | 2 万个请求里 MySQL 查询次数 |
|---|---|---|---|
| 连接池默认参数 | 约 9300～12200 | 约 15 ms | 没统计（出现 1 个 500） |
| 调整连接池后 | 约 18600～18800 | 约 6.4 ms | 20000 |
| 加 Redis 缓存后 | 约 15300～16800 | 约 8.5 ms | 0 |

加缓存后每秒请求数没有提高：本机 MySQL 就在同一台机器上，这一行数据已经在 MySQL 的内存（buffer pool）里，查起来本来就快，而且 MySQL 是多线程的；Redis 执行命令是单线程，50 个并发请求在一个线程上排队，用的又是 Windows 移植版。缓存在这里的作用是让 MySQL 查询从 2 万次降到 0；数据库在远端、负载高或要读磁盘时，才会体现在响应速度上。

### 用 pprof 找到的改进（加了点击计数之后）

服务在 `127.0.0.1:6060` 上开着 pprof，只有本机能访问。同一台机器，`hey -n 10000 -c 50 -disable-redirects`，各跑 3 次取中间值：

| 阶段 | 每秒请求数 | p99 |
|---|---|---|
| 加了点击计数，`INCR`、`SADD` 分两次发 | 约 5700 | 约 18.7 ms |
| 两条命令放进一个 Pipeline | 约 8400 | 约 13.1 ms |

压测时采 10 秒 CPU：约 62% 花在系统调用上（主要是收发网络数据），自己的函数里 `IncrClicks` 占 33%，是 `FindURL`（17%）的两倍，因为它要给 Redis 发两条命令，`FindURL` 只发一条。合成一次发以后，一次跳转和 Redis 的来回从 3 趟减到 2 趟。`GET` 没有一起放进去：要先知道短码存在，才能给它加点击数。

## 计划

- 压测"每次跳转都 UPDATE MySQL"的做法，和现在 Redis 攒着批量写回对比
- compose 里的 Redis 加持久化（AOF）和数据卷：现在没写回 MySQL 的点击数只在 Redis 容器里
