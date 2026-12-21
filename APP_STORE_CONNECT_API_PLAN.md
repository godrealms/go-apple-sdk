# 🚀 go-apple-sdk: App Store Connect API 完整实现与演进计划

## 背景与愿景 (Background & Vision)

目前 `go-apple-sdk` 已经实现了大部分 App Store Server API 的功能（如交易查询、历史记录、退款、订阅管理和服务器通知）。然而，为了让本 SDK 成为一个名副其实且全面的 Apple 生态集成工具，我们需要完整支持 **App Store Connect API**。

App Store Connect API 是一个极其庞大且复杂的 REST API 系统，包含了数百个 Endpoint，用于自动化执行在 Apple Developer 网站和 App Store Connect 上的几乎所有任务。它完全遵循 [JSON:API 规范](https://jsonapi.org/)。

由于其体量和复杂性，我们必须制定一个结构化、分阶段的实施计划，确保架构的高可扩展性、类型安全和易用性。

---

## 🏗️ 核心架构挑战与设计原则 (Architecture & Design Principles)

1. **JSON:API 规范的深度解析**:
   * App Store Connect API 的请求和响应结构非常复杂，大量使用 `data`, `attributes`, `relationships`, `included` 等嵌套层级。
   * **解决方案**: 在 `types/` 目录下设计高度复用且支持泛型的 Go 结构体（如 `Document[T]`, `ResourceObject`, `Relationship`, `Included`）来反序列化这些数据，避免重复定义。

2. **复杂的查询参数 (Query Builder)**:
   * 接口广泛使用结构化参数，如过滤 (`filter[bundleId]=...`)、字段选择 (`fields[apps]=...`)、关联包含 (`include=...`)、排序 (`sort=-name`) 和分页 (`limit=200`)。
   * **解决方案**: 实现一个强类型的流式 Query Builder（例如 `NewQuery().Filter("bundleId", "com.example.app").Include("appStoreVersions").Limit(200)`），自动转换为正确的 URL 编码。

3. **分页 (Pagination) 与速率限制 (Rate Limiting)**:
   * API 响应中包含 `links.next` 用于游标分页。同时，Apple 对 API 有严格的调用频率限制。
   * **解决方案**: 封装自动处理游标分页的迭代器 (Iterator) 模式。在 HTTP Client 层面增加遵循 `X-Rate-Limit` 响应头的自动退避重试 (Backoff & Retry) 机制。

4. **标准化错误处理 (Error Handling)**:
   * App Store Connect 返回的错误通常是一个包含多个错误对象的数组 (`{"errors": [{"status": "409", "code": "STATE_ERROR", "title": "..."}]}`)。
   * **解决方案**: 定义专门的 `AppStoreConnectError` 类型，实现 `error` 接口，方便调用者通过 `errors.As` 提取具体业务错误码。

5. **高内聚低耦合的模块化路由**:
   * 不能把数百个方法都挂载到单一的 `*Apple.Client` 实例上。
   * **解决方案**: 采用命名空间路由设计。例如：
     ```go
     client.AppStoreConnect().Apps().List(ctx, query)
     client.AppStoreConnect().TestFlight().GetBuild(ctx, buildId)
     client.AppStoreConnect().Sales().DownloadReport(ctx, filter)
     ```

---

## 📅 实施路线图 (Roadmap)

### 阶段一：基础设施建设 (Foundation)
**目标**：搭建坚实的底层骨架，解决现有工程问题，确保后续添加接口时只需关注业务逻辑。

- [x] **修复现有工程问题**: 重构 `examples/` 目录结构，解决多个 `main` 函数冲突导致的编译和测试失败问题。每个示例拆到独立子目录 (`examples/app-store-server/<feature>/main.go`)，`go build ./...` 与 `go vet ./...` 全量通过。
- [x] **JSON:API 基础模型**: 在 `app-store-connect/jsonapi.go` 实现泛型 `Document[T]`、`Resource[T]`、`Relationship` (含 `AsOne`/`AsMany`)、`ResourceIdentifier`、`Links`。支持单资源与集合两种文档形态，未知字段容忍。
- [x] **Query Builder**: `app-store-connect/query.go` 中的 `Query` 支持 `Filter` / `Fields` / `Include` / `Sort` / `Limit` / `Cursor` / `Set` / `Clone`，编码结果按 key 字母序确定性排序，便于测试断言。
- [x] **错误处理与分页模块**: `errors.go` 中的 `APIError` 实现 `error` 接口并通过 `errors.As` 提取、提供 `HasCode` 快捷方法；`ClientError` 区分本地故障。`paginator.go` 中的泛型 `Paginator[T]` 自动跟随 `links.next`，并提供 `All()` 一次性消费。
- [x] **测试脚手架**: `testing_test.go` 提供 `newTestService` + `loadFixture` 帮助函数，基于 `net/http/httptest.Server` + `testdata/*.json` 夹具驱动。覆盖率 80.7%，达到阶段五目标线。
- [x] **跑通首个接口**: `apps.go` 实现 `AppsService.List`、`AppsService.Get`、`AppsService.ListIterator`、`AppsService.ListAll`。根 `*Apple.Client` 通过 `Client.AppStoreConnect()` 工厂方法注入无 scope JWT 的 `Authorizer`，打通鉴权 → Query Builder → JSON:API 解码 → 错误处理 → 分页 全链路。示例见 `examples/app-store-connect/apps-list/main.go`。

### 阶段二：核心高频业务落地 (Core Modules)
**目标**：优先实现开发者和数据团队最关心的三大核心痛点功能。

- [x] **App 基础信息管理 (Apps & App Infos)**
  - 获取账号下应用列表及单应用详情 (`GET /v1/apps`, `GET /v1/apps/{id}`) —— `AppsService.List` / `Get` / `ListIterator` / `ListAll`
  - 修改应用基础信息 (`PATCH /v1/apps/{id}`) —— `AppsService.Update` + 链式 `NewAppUpdate()` Builder
- [x] **销售与财务报表下载 (Sales & Finance Reports)**
  - 下载销售报表 (`GET /v1/salesReports`) —— `ReportsService.DownloadSalesReport`；`service.doRaw()` 透明处理 gzip payload（`application/a-gzip` Content-Type 以及 magic-number 嗅探两种回退路径）
  - 下载财务结算报表 (`GET /v1/financeReports`) —— `ReportsService.DownloadFinanceReport`
- [x] **用户评论管理 (Customer Reviews)**
  - 拉取 App Store 用户评价 (`GET /v1/apps/{id}/customerReviews`, `GET /v1/customerReviews/{id}`) —— `CustomerReviewsService.ListForApp` / `ListForAppIterator` / `Get`
  - 自动化回复用户评价 (`POST /v1/customerReviewResponses`, `DELETE /v1/customerReviewResponses/{id}`) —— `CustomerReviewsService.Respond` / `DeleteResponse`
  - 全部通过 httptest + fixture 覆盖，阶段二结束 coverage 83.6%

### 阶段三：CI/CD 与 TestFlight 自动化 (DevOps Automation)
**目标**：赋能开发团队，支持将 SDK 集成到 CI/CD 流水线（如 GitHub Actions, Jenkins）中。

- [x] **TestFlight 构建与测试管理**
  - 获取和管理构建版本 (`GET /v1/builds`, `PATCH /v1/builds/{id}`) —— `BuildsService.List` / `Get` / `ListIterator` / `ListAll` / `Update` + `NewBuildUpdate()` Builder
  - 管理测试群组 (`GET/POST /v1/betaGroups`) —— `BetaGroupsService.List` / `Get` / `Create` / `Delete` / `AddBuilds` / `AddBetaTesters`（后两者操作 JSON:API relationships 子资源）
  - 邀请测试人员 (`POST /v1/betaTesterInvitations`) —— `BetaTesterInvitationsService.Create`
- [x] **证书与描述文件管理 (Provisioning)**
  - 管理 Bundle ID (`GET/POST/DELETE /v1/bundleIds`) —— `BundleIDsService.List` / `Get` / `Create` / `Delete`
  - 查询和管理证书 (`GET/POST/DELETE /v1/certificates`) —— `CertificatesService.List` / `Get` / `Create`（base64 CSR）/ `Delete`
  - 管理 Provisioning Profiles (`GET/POST/DELETE /v1/profiles`) —— `ProfilesService.List` / `Get` / `Create`（自动绑定 bundleId / certificates / devices 关系）/ `Delete`
- [x] **用户与权限管理 (Users & Roles)**
  - 查询团队成员及权限 (`GET /v1/users`, `PATCH /v1/users/{id}`, `DELETE /v1/users/{id}`) —— `UsersService` + `NewUserUpdate()` Builder（Roles / AllAppsVisible / ProvisioningAllowed）
  - 发送团队邀请 (`GET/POST/DELETE /v1/userInvitations`) —— `UserInvitationsService.Create` 支持 `visibleApps` 关系
  - 阶段三结束包 coverage 85.4%

### 阶段四：App Store 提审与元数据自动化 (Store Submission)
**目标**：实现类似 `fastlane deliver` 的全自动 App Store 提审流和商品管理。

- [x] **版本与提审管理 (App Store Versions & Reviews)**
  - 创建和配置新的 App Store 版本 (`POST /v1/appStoreVersions`) —— `AppStoreVersionsService.Create` / `Get` / `ListForApp` / `ListForAppIterator` / `Update`(+`NewAppStoreVersionUpdate()` Builder) / `Delete` / `SelectBuild`(PATCH `/relationships/build`)
  - 提交应用审核 (`POST /v1/appStoreVersionSubmissions`) —— `AppStoreVersionSubmissionsService.Submit` / `Cancel`
- [x] **应用商店元数据与资产 (Metadata & Media)**
  - 更新多语言的推广文本和 Release Notes (`PATCH /v1/appStoreVersionLocalizations/{id}`) —— `AppStoreVersionLocalizationsService.Create` / `ListForVersion` / `Get` / `Update`(+6-setter Builder: Description / Keywords / MarketingURL / PromotionalText / SupportURL / WhatsNew) / `Delete`
  - 上传应用截图和预览视频 (`POST /v1/appScreenshotSets`, `POST /v1/appScreenshots`) —— `AppScreenshotSetsService.Create` / `Get` / `ListForLocalization` / `Delete`；`AppScreenshotsService.Reserve` / `ExecuteUploadOperations` / `Commit` / `Delete` / `Get` + 一体化 `Upload(setID, filename, bytes)` 封装 Apple 的三步流程（reservation → PUT 到 Apple 返回的上传端点 → 带 md5 校验的 PATCH commit）
- [x] **应用内购买配置管理 (In-App Purchases Configuration)**
  - 动态创建和修改内购商品 (`POST /v1/inAppPurchasesV2`) —— `InAppPurchasesService.ListForApp` / `ListForAppIterator` / `Get` / `Create` / `Update`(+`NewInAppPurchaseUpdate()` Builder) / `Delete`
  - 管理订阅组和价格档位配置 (`POST /v1/subscriptionGroups`) —— `SubscriptionGroupsService.ListForApp` / `ListForAppIterator` / `Get` / `Create` / `Update` / `Delete`
  - 阶段四结束包 coverage 85.3%，示例新增 `version-submit`、`screenshot-upload`、`iap-create` 三个子目录

### 阶段五：工程化规范与社区生态 (Engineering & OSS)
**目标**：打造生产级可用、文档详尽、易于开源社区贡献的高质量 Go 项目。

- [x] **完善使用文档 (Documentation)**
  - `README.md` 全量重写：新增目录、两大模块分章节、18 个 Service 模块清单、Query Builder / 错误处理 / 分页 / 结构化日志实战示例、常用场景（版本提审、截图上传、TestFlight 分发、销售报表）和 10 个可跑的 `examples/` 入口。
  - Service / Logger / Config 等导出符号增加 GoDoc 注释，`revive` 的 `exported` 规则开启且无告警。
- [x] **本地开发规范与静态检查**
  - `.golangci.yml` 精选 errcheck / govet / staticcheck / ineffassign / unused / gofmt / goimports / misspell / bodyclose / revive，legacy 目录（`app-store-server/`、`types/`）按路径豁免，新代码 `app-store-connect/` 按全量规则要求。贡献者可本地 `golangci-lint run` 自检。
  - 贡献指南要求本地跑 `go build ./...` / `go vet ./...` / `go test -race ./...`，`app-store-connect` 包覆盖率保持 ≥ 80%（当前 83.3%）。本仓库作为纯 SDK 库不强制 CI 流水线，交由调用方在自己的 CI 中引入时按需启用。
- [x] **健壮性与可观测性**
  - `AppStoreConnect.Logger` / `LogRecord` / `LoggerFunc` 结构化日志 Hook：无日志库硬依赖，一次调用即可对接 slog / zap / logrus；`do()` 与 `doRaw()` 全部进出路径（URL 解析、序列化、鉴权、传输、解压、非 2xx）都统一走 `logRequest` 埋点。
  - 所有 App Store Connect API 方法以 `context.Context` 作为第一参数，支持 per-request 超时与取消；默认 `http.Client` 30s 超时，用户可自定义。

### 阶段六：全量 API 覆盖（已完成 ✅）
**目标**：基于 `docs/superpowers/specs/2026-04-16-asc-full-coverage-design.md` 把手写精品 Service 之外的所有 Apple OpenAPI 资源与 sub-path 通过 codegen 100% 补齐。

- [x] **6.1 Generator 脚手架**：`internal/cmd/gen-asc/` 可运行，`go run ./internal/cmd/gen-asc -mode=list` 列出所有非 skip 的 Apple 资源；`-mode=dump-ir` 产出完整 IR JSON。vendor 了 Apple 官方 OpenAPI 4.3 spec 并用 SHA256 锁定。
- [x] **6.2 类型生成**：扩展 `ir` 与 `parser` 解析全部 `components.schemas`（含 `$ref`、枚举、嵌套结构体提升、循环引用指针打断、手写类型复用），从 IR 生成 `app-store-connect/zz_generated_types.go`（4,067 个类型定义）。
- [x] **6.3 Service 生成**：采用细粒度 per-method/path skip 策略，保留全部手写精品 Service 的 API 契约，为手写 hub 资源自动扩展剩余 sub-path 与未手写方法，为其余 170 个资源生成 `zz_generated_<resource>.go` 与 `zz_generated_service_wiring.go`。
- [x] **6.4 Smoke test + Golden**：为每个生成方法自动生成 `zz_generated_<resource>_test.go` smoke test，生成确定性清单 `zz_generated_golden.json`，并新增手写 `app-store-connect/golden_test.go` 做 `TestGoldenFreshness`（SHA256 校验）与反射方法存在性校验。
- [x] **6.5 首次全量 gen + 迭代修复**：完成全量生成（373 个生成文件、185 个资源、4,067 个类型，1,134 生成 + 74 手写 = 1,208 / 1,208 全量覆盖），`go build ./...`、`go vet ./...`、`go test -race ./...`、`golangci-lint run ./...` 全部 0 告警通过，`app-store-connect` 包整体覆盖率 `70.3%`。
- [x] **6.6 Makefile / go:generate / 文档**：新增 `make gen` / `make update-spec`、在 `app-store-connect/doc.go` 加入 `//go:generate` 指令，并更新 `README.md` 与本路线图。

---

## 🚀 行动指南 (Next Steps)

阶段一至阶段六已全部完成，SDK 现已实现 Apple App Store Connect OpenAPI 4.3 全量 API 覆盖。日常维护流程：

1. **同步 Apple 最新 OpenAPI spec**：运行 `make update-spec && make gen`，查看 `git diff app-store-connect/zz_generated_golden.json` 审阅变更。
2. **全量验证**：运行 `go test -race ./...` 与 `golangci-lint run ./...`。
3. **按需升级精品 Service**：若某生成资源需要 Builder 或多步上传/轮询封装，可新增手写 Service 并在 `internal/cmd/gen-asc/skip/skip.txt` 中追加对应路径，然后重新执行 `make gen`。

*(本文档将随着开发的推进进行持续更新和状态追踪。)*