# Luminyra SDK Generator

`sdk-generator` 是 SDK 生成编排器。它把每个服务的契约来源、传输方式和语言目标写进 manifest，再交给 Buf、Protobuf plugins、Connect、grpc-gateway 或 OpenAPI Generator 完成实际代码生成。

这是一个独立的 Go module。中台服务只维护自己的契约和服务声明，SDK Generator 负责跨服务的生成规则、目标语言适配、版本发布和一致性检查。这是独立仓库 `luminyra/sdk-generator`。中台服务只维护自己的契约和服务声明，不需要把生成逻辑复制回各个中台服务。

## 设计边界

这个项目负责 Luminyra 的策略和编排。

- 选择服务的主契约
- 选择公开方法
- 选择 Connect、gRPC 或 REST
- 配置 SDK 目标语言
- 统一认证和 appId 策略
- 生成确定性的计划和发布元数据
- 声明特殊协议和可混合的传输能力

Protobuf 解析、序列化、RPC runtime 和 REST transcoding 由标准开源工具负责。生成的代码可以进入服务自己的 SDK 包，服务之间不共享一个包含全部业务代码的超级 SDK。

## 每个中台的 SDK 支持目标

每个中台都必须进入 SDK 支持矩阵。服务根据契约类型和调用场景声明目标，而不是让所有服务生成一套相同的代码。

| 服务契约 | 基础 SDK | 可选 SDK | 说明 |
| --- | --- | --- | --- |
| Protobuf-first | HTTP/JSON、Go RPC、TypeScript | Swift、Kotlin、Java、Python、Dart、Rust 等 | 使用同一份 Protobuf descriptor 生成低级 client，再叠加认证、分页、错误和重试 facade |
| OpenAPI-first | HTTP/JSON、Go、TypeScript | Swift、Kotlin、Java、Python、Dart、Rust 等 | 由 OpenAPI Generator 适配，RPC 目标要等服务拥有正式 Proto 契约后再登记 |
| 特殊实时协议 | 专用协议 SDK | 按平台提供原生封装 | WebRTC、WebSocket、TCP frame 和流状态机继续使用专用生成器或手写 runtime |

语言目标通过生成器适配器扩展。每个适配器必须固定插件版本、runtime 版本、包名规则、认证注入、错误映射和发布渠道。没有完成这些约束的语言只能登记为规划目标，不能被 manifest 宣称为已发布 SDK。

生成结果按服务分别发布。Go 使用独立 module，TypeScript 使用 npm 包，Swift 使用 Swift Package，Kotlin 和 Java 使用 Maven/Gradle 包，Python 使用 PyPI，Dart 使用 pub.dev，Rust 使用 crates.io。调用方按服务选择依赖，不引入包含所有中台业务的超级 SDK。

## 生成项目与服务项目的边界

SDK Generator 项目拥有以下内容。

- 服务 manifest、目标语言矩阵和生成器版本锁定
- Buf、Connect、grpc-gateway、OpenAPI Generator 等工具的编排
- 生成结果的契约版本、来源摘要和 drift check
- 各语言的通用 runtime、认证注入、错误模型和发布元数据

中台服务项目拥有以下内容。

- Protobuf 或 OpenAPI 主契约
- HTTP binding、RPC service、校验规则和兼容性策略
- 服务特有的业务 facade 需求和公开方法清单
- 服务端实现、注册代码和契约测试

这样可以让所有中台都支持 SDK，同时保持契约和业务语义由服务负责，跨语言生成规则由独立项目统一维护。

## 使用

```sh
GOWORK=off go run ./cmd/luminyra-sdkgen -manifest-dir ./manifests
GOWORK=off go run ./cmd/luminyra-sdkgen -manifest-dir ./manifests -json
GOWORK=off go run ./cmd/luminyra-sdkgen generate -manifest-dir ./manifests -output-dir ./generated
GOWORK=off go run ./cmd/luminyra-sdkgen generate -manifest-dir ./manifests -output-dir ./generated -json
```

输出顺序按服务名排序，便于 CI 检查和生成结果比较。
计划会保留 manifest 中的公开方法、认证模式和 REST generator。数组字段按字典序规范化，保证同一组输入得到相同输出。

backend catalog 中的 `configured` 只代表执行规则已经登记。工具探测和生成计划
不会把生成结果标记为已发布，真实产物仍需通过显式 `-execute` 和服务自身的契约
测试验证。`planned` backend 只输出计划，不调用外部生成器。

`generate` 子命令默认输出每个服务的确定性 backend job 描述。默认模式只描述适配器、输入路径、输出目录和命令模板，不执行外部工具。JSON 中的 `generated` 明确为 `false`，因此计划不能被误读成已生成 SDK。

显式传入 `-execute` 才会启用受限执行器。执行器会先验证所有契约路径，再把产物写入临时目录，全部命令成功后原子替换输出目录。失败时保留既有输出，不发布半成品。执行器只允许 `buf`、`openapi-generator-cli`、服务自有的 `scripts/generate-sdk.sh`，以及受限的 `node clients/typescript/tool/generate.mjs <typescript|swift|kotlin>`。它不会通过 shell 拼接命令，也不会自动下载工具。`custom` 契约必须由服务仓库提供经过审查的 `scripts/generate-sdk.sh`，执行器会按 manifest 的每个 target 调用并传递 `SDK_OUTPUT_DIR` 与 `SDK_TARGET`，缺少脚本时明确失败。

```sh
# 仅输出计划，不执行外部命令
GOWORK=off go run ./cmd/luminyra-sdkgen generate -manifest-dir ./manifests -json

# 在一个服务仓库中显式执行。契约路径相对 -workdir
GOWORK=off go run ./cmd/luminyra-sdkgen generate \
  -manifest-dir /path/to/sdk-generator/manifests \
  -work-dir /path/to/bell \
  -output-dir generated-sdk \
  -execute

# 在包含多个服务仓库的工作区执行。每个服务命令都在
# /path/to/luminyra/<service> 中运行，输出集中写入工作区的 generated-sdk。
GOWORK=off go run ./cmd/luminyra-sdkgen generate \
  -manifest-dir /path/to/sdk-generator/manifests \
  -workspace-root /path/to/luminyra \
  -output-dir generated-sdk \
  -execute
```

`-work-dir` 是单服务执行的兼容参数，`-workdir` 仍可使用。未显式传入
`-execute` 时命令始终只输出计划，不调用本机插件或下载工具。

## 服务仓库接入

共享仓库只提供 reusable workflow，不会自动修改或触发 14 个服务仓库的
CI。每个服务仓库应自行添加一个调用方 workflow，并把 reusable workflow
引用和 `generator-ref` 同时固定到审核过的 40 位提交 SHA。可复制
[`examples/sdk-generator-caller.yml.example`](examples/sdk-generator-caller.yml.example)
作为起点，然后把 `<generator-commit-sha>` 替换成实际的 40 位提交 SHA。

```yaml
jobs:
  sdk-generator:
    uses: luminyra/sdk-generator/.github/workflows/sdk-generator.yml@<generator-commit-sha>
    with:
      generator-ref: <generator-commit-sha>
      service: <service-name>
    permissions:
      contents: read
```

调用方只需要给 `contents: read`。`service` 应填写当前服务仓库对应的服务名，
共享 workflow 会检出调用方服务仓库，再以 sparse checkout 读取
`luminyra/sdk-generator`，最后执行只读的 manifest、plan、服务自身
public-method drift 和产物漂移检查。它不会写回服务仓库，也不会发布包或下载
语言 SDK runtime。迁移期间如果调用方暂时没有填写 `service`，共享 workflow
仍会执行全局 plan 检查，但会明确省略依赖服务工作区的服务级 drift 检查。

建议的触发范围是服务契约、SDK 目录和调用方 workflow 本身。服务如果把
OpenAPI 文件放在其他目录，必须把该目录加入 `paths`，否则契约变更不会触发
检查。首次接入时应先在 Pull Request 中观察 plan 和 Bell 产物保护结果，确认
调用方仓库的默认生成目录没有被改写，再合入主分支。

服务仓库的接入顺序由服务所有者控制。共享 workflow 的版本升级必须通过一
个独立 Pull Request 完成，并同时检查 Generator 的 manifest 计划和服务自身
的契约测试。不要在服务仓库中复制 `sdk-generator` 的 Go 代码或把多个服务
合并成一个超级 SDK。

内置后端映射如下。

| contract | adapter | backend | command 模板 |
| --- | --- | --- | --- |
| `protobuf` | `protobuf` | `buf`、服务自有脚本 | Go 优先 `scripts/generate-sdk.sh`，无脚本时使用 `buf generate --path ${SOURCE} --template api/buf.gen.sdk.yaml`，其他语言使用受限的服务脚本 |
| `openapi` | `openapi` | `openapi-generator`、服务自有脚本 | Go 使用 `openapi-generator-cli generate --input-spec ${SOURCE} --generator-name go`，其他语言使用 `node clients/typescript/tool/generate.mjs ${TARGET}` |
| `mixed` | `mixed` | 分契约执行 | Protobuf 与 OpenAPI 分别预检、生成并汇总到同一服务 staging 目录。两套 Go 产物分别位于 `go/` 与 `openapi-go/`，不共享输出目录，也不拼接未经审计的 shell 命令 |
| `custom` | `custom` | service-owned `scripts/generate-sdk.sh` | 按每个 `${TARGET}` 调用服务脚本，并传递 `SDK_OUTPUT_DIR`、`SDK_TARGET`；缺少脚本时失败 |

manifest 可选的 `source` 字段记录单一契约来源类型和路径。迁移期间没有 `source` 的旧 manifest 仍然有效，job 会把 `input` 标为 `<source path not declared>`，提醒后续执行器补齐输入，而不是猜测或伪造路径。需要组合多个契约输入时使用 `sources` 数组。`source` 仍保留在 job 中作为兼容字段，`sources` 保留全部输入，`input` 对多个路径使用稳定的逗号分隔值。mixed manifest 显式使用 `sources` 时至少包含一个 Protobuf 输入和一个 OpenAPI 输入。

```yaml
service: bell
contract: protobuf
source:
  kind: protobuf
  path: proto/bell/v1/bell.proto
transports: [connect, grpc, rest]
targets: [go, typescript]
```

mixed 服务可以登记多个输入。

```yaml
service: mast
contract: mixed
sources:
  - kind: protobuf
    path: api/proto/mast/v1
  - kind: openapi
    path: clients/openapi.json
transports: [connect, grpc, rest]
targets: [go, typescript]
```

## Manifest

每个服务维护一个 `manifests/<service>.yaml`。`contract` 可以是 `protobuf`、`openapi`、`mixed` 或 `custom`。`mixed` 至少声明两个传输，适合同时提供多种入口的服务。`custom` 必须声明 `protocol` 和 source，并由服务仓库的 `scripts/generate-sdk.sh` 按 target 负责生成。缺少该脚本的服务只生成计划，显式执行会失败。Protobuf 服务可以选择 Connect、gRPC 和 REST。OpenAPI 服务当前只允许 REST，直到它拥有正式的 Protobuf service。

`protocol` 用于声明特殊协议的主类型。`websocket` 和 `tcp` 必须分别包含同名 transport，并且可以与 Connect、gRPC 或 REST 混合。`binary-frame` 同时要求 `websocket` 和 `tcp`，用于需要双通道的自定义协议。一个 manifest 不能同时把 websocket 和 tcp 声明成两个不同的主协议。默认 CLI 输出确定性的 generation plan，`generate` 子命令输出后端 job 描述，二者都不负责实现特殊协议客户端。

`runtime` 记录上游 runtime 名称和可选版本。`package` 记录 SDK 包名、可选版本和 registry。这些字段用于生成计划和发布编排，不会在本项目内下载或发布 runtime、包，也不会替代实际的多语言生成器。

完整字段约束见 [`schemas/manifest.schema.json`](schemas/manifest.schema.json)。`bell.yaml` 和 `atoll.yaml` 是两种契约来源的最小示例。

## 下一步

1. 为全部中台服务补齐 manifest，并为特殊协议登记专用生成器。
2. 把 `buf.yaml` 和 `buf.gen.yaml` 接入每个 Protobuf-first 服务。
3. 建立语言适配器和发布目标，先完成 Go、TypeScript、Swift、Kotlin，再按实际调用场景扩展 Java、Python、Dart 和 Rust。
4. 让 `plan` 输出驱动标准插件生成和 SDK facade 生成。
5. 在 CI 中加入 manifest 校验、`buf lint`、`buf breaking`、生成结果 drift check 和包发布前的契约测试。

### 公开方法命名空间与漂移检查

`public_methods` 使用 `服务/操作` 形式，例如 `InboxService/ListInbox` 或
`rest/listOffers`。这样同名 RPC 不会在不同服务之间碰撞，也不会把后台服务
方法隐式暴露给 SDK。Protobuf 服务的来源是服务仓库的 `clients/rpc.json`，其
它服务的 REST 方法来源是 OpenAPI 的 `operationId`。

在包含中台服务目录的工作区执行只读漂移检查：

```sh
GOWORK=off go run ./cmd/luminyra-sdkgen check-drift \
  -manifest-dir ./manifests \
  -workspace-root /path/to/luminyra
```

检查会比较 manifest 与服务拥有的 allowlist，发现新增、删除或重命名方法时
失败。特殊协议服务只有在明确登记 `public_methods` 后才参与检查，不会凭空从
二进制帧或 WebRTC 代码推断业务方法。
