# Changelog

本项目遵循 [语义化版本](https://semver.org/lang/zh-CN/)。自 `v2.0.0` 起模块路径为
`github.com/godrealms/go-apple-sdk/v2`，import 需相应更新。

## v2.3.1 - 2026-12-21

### Fixed

- **`internal/cmd/gen-asc/skip` 支持 HTTP Method 级跳过并补齐 7 个遗漏接口**：
  - `skip.txt` 新增三段式规则 `resource METHOD path-pattern`（向后兼容 1 段和 2 段规则），`skip.Set` 新增 `SkipOp(resource, method, path)`。
  - 修复此前按路径跳过导致 7 个未手写的 OpenAPI 4.3 operation 被一并过滤的问题，补齐生成：
    - `AppStoreVersionsService.GetRelationshipsBuild`（`GET /v1/appStoreVersions/{id}/relationships/build`）
    - `BetaGroupsService.Update`（`PATCH /v1/betaGroups/{id}`）
    - `BetaGroupsService.GetRelationshipsBetaTesters`（`GET /v1/betaGroups/{id}/relationships/betaTesters`）
    - `BetaGroupsService.GetRelationshipsBuilds`（`GET /v1/betaGroups/{id}/relationships/builds`）
    - `BundleIDsService.Update`（`PATCH /v1/bundleIds/{id}`）
    - `CertificatesService.Update`（`PATCH /v1/certificates/{id}`）
    - `ReviewSubmissionItemsService.Update`（`PATCH /v1/reviewSubmissionItems/{id}`，挂载至 `svc.ReviewSubmissionItems()`）
  - 现已实现 Apple OpenAPI 4.3 全部 **1,208 / 1,208（100.0%）** operation 覆盖（1,134 生成 + 74 手写）。

## v2.3.0 - 2026-12-21

### 阶段六：App Store Connect API 100% 全量覆盖（OpenAPI 4.3）

#### Added

- **App Store Connect 全量 API 覆盖**：基于 Apple 官方 OpenAPI 4.3 规范，通过 `internal/cmd/gen-asc` 代码生成器生成 **371 个文件**、**4,067 个强类型 Schema/枚举** 与 **184 个资源**（19 个手写精品 Service + 169 个自动生成 Service，共 **188 个子服务入口**），全部统一挂载在同一 `*AppStoreConnect.Service` 上，与现有 19 个手写 Service 共享同一套鉴权、重试、日志 Hook 与路径穿越防护，向后兼容零破坏。
- **细粒度 per-path Skip 与手写 Hub 资源无缝扩展**：`internal/cmd/gen-asc/skip/skip.txt` 升级为路径级跳过策略，手写 hub 资源（`apps`、`builds`、`appStoreVersions`、`betaGroups`、`inAppPurchases` 等）保留全部手写精品方法不变，其余 sub-path（如 `svc.Apps().GetAppInfos(...)`、`svc.Builds().GetPerfPowerMetrics(...)` 等）自动追加到对应的手写 `*Service` 类型上。
- **`internal/cmd/gen-asc` 完整代码生成管线**：
  - 扩展 `ir` 与 `parser`（新增 `parser/schema.go`），完整解析 `components.schemas`（`$ref`、枚举、嵌套结构体提升、指针破环、复用 24 个手写类型）、path/query 参数、请求体及 JSON / CSV / 204 响应；
  - 新增 `internal/cmd/gen-asc/render` 渲染器，统一通过 `go/format` 输出 `zz_generated_types.go`、`zz_generated_service_wiring.go`、`zz_generated_<resource>.go`、`zz_generated_<resource>_test.go` 与确定性清单 `zz_generated_golden.json`；
  - `gen-asc` CLI 新增 `-mode=gen`、`-out`、`-only`、`-dry-run` 选项。
- **三层自动化验证体系**：
  - 为每个生成的 API 方法自动生成 `httptest` smoke test，校验 HTTP 方法、路径参数替换、请求体 JSON 合法性与响应解码；
  - 新增手写 `app-store-connect/golden_test.go`（`TestGoldenFreshness` 校验 vendored spec SHA256 与 golden 一致性，`TestGoldenServiceMethodsExist` 通过反射校验所有服务入口与方法）；
  - `openapi_contract_test.go` 扩展覆盖全部生成端点的路径与 HTTP 方法契约校验。
- **工具链与文档集成**：`Makefile` 新增 `make gen` / `make update-spec` 目标；`app-store-connect/doc.go` 新增 `//go:generate` 指令；同步更新 `README.md` 与 `APP_STORE_CONNECT_API_PLAN.md`。

#### Engineering & Tests

- 全量验收：`make gen` 与 `go generate ./app-store-connect` 字节级可复现；`go vet ./...`、`go test -race -cover ./...`（`app-store-connect` `70.3%`、`gen-asc/naming` `96.8%`、`parser` `84.3%`、`render` `80.7%`、`skip` `92.0%`）与 `golangci-lint run ./...`（`0 issues`）全部通过。

## v2.2.0 - 2026-12-17

### 全仓深度代码审查与工程加固批次（2026-12-17）

#### Added

- **`AppStoreConnect.ReviewSubmissionsService`**（`svc.ReviewSubmissions()`）：新增 Apple 现行推荐的提审工作流（`Create`、`Get`、`ListForApp`、`ListForAppIterator`、`AddVersionItem`、`Submit`、`Cancel` 以及一站式 `SubmitVersion` 助手），替代 Apple OpenAPI 已废弃的 `POST /v1/appStoreVersionSubmissions`（原 `AppStoreVersionSubmissionsService` 保留向后兼容并标注 `Deprecated`）。
- **根 `Client` 可观测性与传输配置项**：新增 `WithTimeout`（支持 `WithTimeout(0)` 交由单请求 `context.Context` 控制长传/流式超时）、`WithRetry`、`WithDebugLogging`、`WithErrorLogger`、`WithASCLogger`、`WithASCRetry`、`WithMiddleware`；`RequestParams` 新增无状态 `Service` 字段；新增结构化 `*ServerAPIError`（支持 `errors.As` 读取 `StatusCode`、`ErrorCode`、`RawErrorCode`、`ErrorMessage`、`Details`、`RawBody`）。
- **`AppStoreConnect` 重试、限流与流式报表能力**：`AppStoreConnect.Config` 新增 `MaxRetries`、`RetryBaseDelay`、`MaxRetryWait`、`MaxResponseBytes` 与 `Logger` 钩子；`ReportsService` 新增流式下载接口 `DownloadSalesReportStream` 与 `DownloadFinanceReportStream`。
- **App Store Server Notifications V2 与 JWS 最新协议对齐**：
  - 新增 `types.JWSAppTransaction` 与 `types.AppTransactionDecodedPayload`（支持 `ONE_TIME_CHARGE` 通知的 `appData.signedAppTransactionInfo` 验签解码）；
  - `V2.ResponseBodyV2DecodedPayload` 新增 `Summary`（`RENEWAL_EXTENSION` + `SUMMARY`）与 `AppData`（`ONE_TIME_CHARGE`）载体及 `HasData()` / `HasSummary()` / `HasAppData()` 辅助方法；
  - `JWSTransactionDecodedPayload` 补齐 `appTransactionId`、`offerPeriod`、`price`、`currency`、`isUpgraded`、`revocationType`、`revocationPercentage` 等字段；`JWSRenewalInfoDecodedPayload` 补齐 `appAccountToken`、`appTransactionId`、`currency`、`eligibleWinBackOfferIds`、`offerPeriod`、`renewalPrice`；
  - `types` 枚举新增 `NOTIFICATION_TYPE_RESCIND_CONSENT`、`NOTIFICATION_TYPE_ONE_TIME_CHARGE`、`SUBTYPE_UNREPORTED`、`SUBTYPE_ACTIVE_TOKEN_REMINDER` 等常量。

#### Fixed

- **私钥解析与 JWT 缓存复用**：根 `Client` 缓存 `*ecdsa.PrivateKey` 以及有效期内的 App Store Server JWT / App Store Connect 无作用域 JWT；`Client.AppStoreConnect()` 改为 `sync.Once` 共享底层连接池并继承 `WithServiceBaseURL` 与自定义超时；修复遗留 `Client.Request` 访问 `AppStoreConnectClient` 时带查询参数导致 `scope` 签名 401 的问题，并规范化 `GenerateAppStoreConnectAuthorizationJWT` 的 `method`/`endpoint`。
- **Resty 响应解码、退避重试与请求体回放**：
  - 修复 Resty 对非 JSON/XML `Content-Type`（如代理/WAF 返回 `200 OK` `text/html` 或漏设 `Content-Type` 被嗅探为 `text/plain`）静默跳过 `Result` 反序列化并返回 `nil` 错误的问题；
  - 修复 Resty 内部 `RetryWaitTime` 下限将 `Retry-After: 0` / `1` 强行抬高至默认 `3s` 的问题；统一限制仅幂等 HTTP 方法（`GET`/`HEAD`/`OPTIONS`/`PUT`/`DELETE`）对 `429`/`502`/`503`/`504` 与瞬时传输层 `*url.Error` 重试，并在 `Retry-After` 超上限或超出 `ctx.Deadline()` 时立即失败返回；
  - 修复幂等 `PUT` 携带 `io.Reader` 请求体在重试或 `307`/`308` 重定向时被耗尽发出 0 字节空包的问题；
  - 修复 `QueryParams` 对 SDK 具名类型、切片及值类型 `[N]byte` 数组的编码，消除 typed-nil `Body`/`Result` 指针与 `nil` `ClientOption` 触发的反射 panic。
- **JWS 证书链验签与解码边界**：
  - 修正过期错误分级顺序：先在叶子证书有效期窗口内校验完整证书链与 Apple OID，仅当真实 Apple 链合法但当前时间已过期时才归类为 `ReasonExpired`（伪造链或空探针链准确返回 `ReasonChain`）；
  - 严格校验 ES256 原始签名固定 64 字节（`r||s`）并拒绝 `r == 0` 或 `s == 0`；拒绝顶层 `null` 或空 JSON 签名载荷（返回 `ReasonStructure`）；复用 SHA-256 哈希器减少热路径分配。
- **App Store Connect 服务与分页器**：
  - 修复 `ReportsService` 在标准库自动解压与 `Content-Type: application/a-gzip` 组合下的双重 gunzip 报错与魔数嗅探；修复 `boundedStreamReader` 在触达 `MaxResponseBytes` 边界遇到 `(0, nil)` 读取时可能漏检超限流的问题；
  - 修复 `Paginator` 不支持带查询参数的相对 `links.next` 链接问题，并增加循环分页链接检测；
  - `UsersService.Update` 补齐 `VisibleApps(...)` 关系更新与非粘滞链式角色校验；`AppScreenshotsService` 补齐空文件预检并在分片上传失败时保留 `APIError.RawBody`；`InAppPurchasesService.Create` 补齐 `ProductID` 必填校验；
  - 全仓 `app-store-connect`（18 个 Service）与 `app-store-server` 统一校验空字符串/纯空白路径 ID，并为所有导出错误类型、`Document`、`Paginator`、`VerificationError` 补齐 nil receiver 安全保护。
- **`internal/cmd/gen-asc` 代码生成器**：支持多版本路径（`/v1`、`/v2`、`/v3`、`/v10` 数值版本号比较、优先保留非废弃最高版本、跨碰撞桶稳定去重），修复 `naming.ToPascal` 数字接缩写词命名（如 `v2Url` → `V2URL`）及 `-apply-skip=false` 页脚统计输出。

#### Security

- **重定向降级阻断与凭证剥离**：`AppStoreConnect.NewSafeHTTPClient` 与根 `Client` Resty 重定向策略统一阻断整条重定向链任意跳的 `HTTPS -> HTTP` 明文降级，并在跨源/跨协议跳转时自动剥离 `Authorization`、`Cookie`、`Proxy-Authorization`。
- **跨源请求与路径穿越防护**：`AppStoreConnect` 的 `resolveURL`（含分页 `links.next`）严格校验同源与反向代理 `BaseURL` 路径前缀边界，拒绝 `.` / `..`（含 `%2e` 编码）穿越；HTTPS 模式下 `ExecuteUploadOperations` 拒绝明文 HTTP 上传地址；根 `Client.Request` 新增 `validateRequestPath` 及 `PathParams` / `RawPathParams` 校验，拦截跨源 URL、协议相对 URL（`//`）、fragment 及路径穿越段。
- **内存上限保护与日志全量脱敏**：根 `Client` 与 `AppStoreConnect` 全链路（JSON、报表、流式错误响应、分片上传响应）默认启用 64 MiB 响应体上限防止恶意大包 OOM；默认关闭库内标准库 `log` 噪音与 Resty 默认 `Stderr` 输出；诊断日志补齐响应头 `Set-Cookie` 与非规范大小写敏感头的全量 `[REDACTED]` 脱敏。

#### Changed

- **Go 版本升级**：最低支持 Go 版本升级至 **`go 1.26.0`**（`toolchain go1.26.12`，同步升级 `golang.org/x/net v0.65.0` 与 CI 测试矩阵，`govulncheck ./...` 零漏洞）。

#### Engineering & Tests

- **CI 与工具链**：`ci.yml` 测试矩阵升级至 `go: ["1.26.x"]` + `"stable"`，固定 `lint` 任务为 `go-version: "1.26.x"` 以匹配 `golangci-lint v2.12.1`，并在 Windows `go mod tidy` 校验步骤显式声明 `shell: bash`；`govulncheck` 工作流统一使用 `go-version: stable`；加固 `scripts/update-spec.sh` 并为 `scripts/*.sh` 赋予可执行权限；同步更新 `README.md` 与 `examples/`。
- **测试覆盖率**：新增 OpenAPI 4.3 契约测试与全量边界回归测试（根包 `79.0%`、`app-store-connect` `82.1%`、`app-store-server` `78.7%`、`app-store-server-notifications` `100.0%`、`jws` `92.6%`、`gen-asc/parser` `91.7%`）。

## v2.1.1 - 2026-12-16

### Changed

- 构建兼容：将 `go.mod` 最低 Go 版本要求下调至 `go 1.24.0`（同步 `golang.org/x/net v0.48.0`），兼顾下游 Go 1.24 环境接入与跨平台 CI 测试（Windows LF 行尾与 `bash` 覆盖率脚本修正）。

## v2.1.0 - 2026-12-16

### Added

- `app-store-server`：新增 `SendConsumptionInformationV2`（App Store Server API V2 消费信息上报接口）及配套 `DeliveryStatus` / `RefundPreference` V2 枚举常量与单元测试。
- `jws`：正式提交内嵌的 `jws/apple_root_ca_g3.pem`（Apple Root CA - G3 根证书），确保 `go get` 模块分发开箱即用。

## v2.0.0 - 2026-07-08

> **破坏性发布**：模块路径迁移到 `github.com/godrealms/go-apple-sdk/v2`。升级请将所有
> import 从 `github.com/godrealms/go-apple-sdk/...` 改为
> `github.com/godrealms/go-apple-sdk/v2/...`，并执行
> `go get github.com/godrealms/go-apple-sdk/v2@v2.0.0`。本版本一次性合并自 `v1.0.0`
> 以来累积的全部破坏性变更（JWS 完整证书链校验、`context.Context` 迁移、
> `GetNotificationHistory` 签名变更等，详见下方）。

### 代码审查修复批次（2026-07）

#### Fixed

- `types.Timestamp.Time()` 此前整除 1000 丢弃毫秒；改用 `time.UnixMilli`，保留 Apple 毫秒精度。
- `types.StorefrontCountryCode.IsValid()` 逻辑反转（`return s == ""`）已修正为 `len(s) == 3`。
- 遗留 `Client.Request` 的 `[]string` 查询参数此前用 `SetQueryParam`（覆盖）只保留最后一个值，
  改用 `QueryParam.Add` 保留全部多值。
- `Client.handleError` 对 3xx 响应此前静默返回 `nil`（调用方误判成功）；现对任何非 2xx 返回错误。
- **`AppStoreServer.GetNotificationHistory`（BREAKING 签名变更）**：此前返回空结构体 `struct{}`
  丢弃全部响应，且把 `paginationToken` 错放进 POST body。现返回填充完整字段的
  `NotificationHistoryResponse`，`paginationToken` 作为查询参数，筛选条件通过新增的
  `NotificationHistoryRequest` 传入 —— 签名变为
  `GetNotificationHistory(ctx, client, NotificationHistoryRequest, paginationToken)`。
- `AppStoreConnect` 的 URL 构造此前未转义调用方 ID，恶意 ID 可注入查询参数/fragment；
  `resolveURL` 现对相对路径段做百分号编码。
- `types.ParsePrivateKey` PKCS#8 分支的 `err` 变量遮蔽已消除（安全关键路径）。
- `NewConfig` 现只在裸 base64 输入上补 PEM 头尾，不再对已带 PEM 头的输入二次包裹。

#### Security

- **凭证脱敏**：`Client.handleError` 的诊断日志此前会打印含 `Authorization: Bearer <JWT>`
  的完整请求头；现对 `Authorization` / `Cookie` / `Proxy-Authorization` 脱敏。
- **并发安全**：根 `Client` 的 `SetService` 此前非同步改写共享状态（数据竞争，`-race` 可检出）。
  改为构造期一次性装配每服务独立的 resty client + 互斥保护的服务选择器；连接池不再被丢弃。
- **供应链**：升级 `golang.org/x/net`→v0.56.0、`golang-jwt/jwt/v5`→v5.3.1，`go.mod` 固定
  `go 1.25` + `toolchain go1.26.4`。`govulncheck ./...` 从 11 个可达漏洞降为 **0**。

#### Added

- `WithServiceBaseURL(service, url)` 客户端 Option：覆盖某服务的 base URL（便于测试/代理/mock）。
- 工程化：GitHub Actions CI（多 OS + `-race` + 覆盖率）、`govulncheck` workflow、Dependabot、
  `SECURITY.md`、`Makefile`；`.golangci.yml` 迁移到 v2 schema（此前因版本不兼容加载失败）。
- 回归测试：为上述每个 bug 补充失败→转绿的回归测试；根包覆盖率 0%→60%、`types` 8.5%→45%、
  `app-store-server` 0%→17%。

### Security

- **JWS chain validation**: 所有 JWS 验签路径现在执行完整 RFC 5280 证书链校验，验到内嵌的 Apple Root CA G3，且强制 leaf cert 携带 Apple receipt-signing OID。此前 SDK 仅校验 JWS 签名本身，接受任意 CA 签发的 leaf cert —— 这意味着每个使用 `SignedPayload.DecodedPayload`、`JWSTransaction.Decrypt`、`JWSRenewalInfo.Decrypt` 的接入方都可以被冒充。**影响范围：** 所有消费 App Store Server Notifications V2 或 App Store Server API 返回的 SignedTransactionInfo / SignedRenewalInfo 的代码。

  **必要操作：**

  - 如果你之前依赖 `Decrypt()` / `DecodedPayload()` 接受非 Apple 签名的 payload（比如自签测试桩），改用新的 `DecryptWith(v)` / `DecodedPayloadWith(v)` 方法 + 自定义 `*jws.Verifier`。
  - **`types.X5c.GetPublicKey()` 已删除**。它返回 leaf cert 但不验链，是漏洞的关键点之一。调用它的代码会直接编译失败 —— 迁移到 `jws.Verifier`。

### Added

- 新增顶层包 `github.com/godrealms/go-apple-sdk/v2/jws`：
  - `*Verifier` + `NewVerifier(opts ...Option)`（`WithRootCAs` / `WithRequiredOIDs` / `WithClock`）
  - `VerifyAndDecode[T any](v *Verifier, raw string) (*T, error)` 泛型入口
  - `DefaultVerifier()` 进程级单例（`sync.Once`），内嵌 Apple Root CA G3
  - `*VerificationError` + `ReasonCode` 枚举（`structure` / `chain` / `oid` / `expired` / `signature`）
  - `OIDAppleReceiptSigning` (`1.2.840.113635.100.6.11.1`) 常量；`OIDAppleNotificationSigning` (`1.2.840.113635.100.6.29`) 常量预留但**默认不启用**（待真实 sandbox 通知抓包确认）
- `internal/testchain/` 测试助手：在内存里生成完整 ECDSA 链 + 用 leaf key 签 JWS。仓库内任何包都可以 import，外部不能。
- `scripts/update-root-ca.sh`：从 Apple 官方源刷新 `jws/apple_root_ca_g3.pem`，带 SHA-256 校验。

### Changed

- `JWSTransaction.Decrypt`、`JWSRenewalInfo.Decrypt`、`SignedPayload.DecodedPayload` 失败时返回 `*jws.VerificationError`（仍满足 `error` 接口；用 `errors.As` 解包获取 `Reason`）。只检查 `err != nil` 的旧代码继续工作。
- `types/JWSDecodedHeader.go` 折叠为类型别名：`X5c = jws.X5c`、`JWSDecodedHeader = jws.Header`。仅向前兼容用。

### Removed

- `types/x5c.go`（孤儿副本，`X5c` 类型与 `JWSDecodedHeader.go` 内的小写 `x5c` 类型重复，且仓库内部从未引用）。
- 三处复制粘贴的 `parseSignedPayload`，以及它们附带的 RSA / ASN.1 兜底验签分支。Apple 文档明确这些 payload 用 ES256，兜底逻辑只会扩大攻击面。

### Test infrastructure

- 91.0% jws/ 包测试覆盖率（含 13 项验证矩阵 + 并发 stress test + chain / signature / OID / option 单元测试）。
- 三处 caller 迁移测试（types/JWSTransaction、types/JWSRenewalInfo、app-store-server-notifications/V2）确认 `DefaultVerifier` 拒绝测试链 + 自定义 `Verifier` 接受测试链。
