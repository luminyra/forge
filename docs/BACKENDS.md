# SDK backend 约定

`backends.yaml` 是四种目标语言的统一 backend 目录。
服务 manifest 只声明契约、传输和目标语言，工具选择、输出目录和版本来源由
backend 目录集中约束。

`status: configured` 表示 backend 的执行器、输入约定和检查命令已经登记，生成
计划可以稳定输出。它不表示本次 checkout 已经安装工具、生成代码或发布包。
`status: planned` 表示需要服务所有者提供专用执行器，当前只允许生成计划。

## 语言与契约

| 目标 | Protobuf | OpenAPI | Mixed | Custom |
| --- | --- | --- | --- | --- |
| Go | Buf 生成 Protobuf、gRPC、Connect | OpenAPI Generator | Protobuf 与 OpenAPI 组合 | 服务仓库的 `scripts/generate-sdk.sh` |
| TypeScript | 服务仓库的 `sdk/typescript/tool/generate.mjs` | 同一脚本的 OpenAPI 分支 | 同一脚本按 API 面生成 | 服务仓库的 `scripts/generate-sdk.sh` |
| Swift | 服务仓库脚本生成 | 同一脚本的 OpenAPI 分支 | 同一脚本按 API 面生成 | 服务仓库的 `scripts/generate-sdk.sh` |
| Kotlin | 服务仓库脚本生成 | 同一脚本的 OpenAPI 分支 | 同一脚本按 API 面生成 | 服务仓库的 `scripts/generate-sdk.sh` |

TypeScript、Swift、Kotlin 当前沿用各服务已有的生成脚本和锁文件。目录接入后，
仍需在服务仓库中通过语言对应的 drift 检查验证产物。统一 Generator 不会凭空
把 OpenAPI 反向生成成 RPC，也不会把 Parley 或 Pier 的特殊协议伪装成标准 REST。

## 版本与输出

每个 backend 必须填写 `version_source`。Buf CLI 版本和配置 schema 分开记录在
`tool-versions.yaml`，语言 runtime 版本由服务的 npm、SwiftPM 或 Gradle 锁文件
管理。默认输出目录是 `generated/{service}/{target}`，这是 Forge 的隔离 staging
目录，不是服务仓库的发布目录。服务脚本必须把语言产物投影到当前服务的
`sdk/<language>`，不能写入另一个服务的目录。当前 executor 将一个服务的所有语言
命令放进同一 staging 根目录，标准服务最终应形成 `sdk/go`、`sdk/typescript`、
`sdk/swift` 和 `sdk/kotlin`，特殊服务可以额外保留 `sdk/react` 或协议专用目录。

`defaults.output_templates` 记录每种语言在 Forge staging 中的目标目录。它是生成
计划和审计的目录约定，服务脚本仍负责决定最终包的发布目录。`sdk/typescript/tool/generate.mjs`
是服务已有的多语言生成脚本，名称保留历史兼容性，并不表示只生成 TypeScript。
对于 `mixed` 服务，Forge staging 中的 Protobuf Go 产物使用 `go/`，OpenAPI Go 产物使用
`openapi-go/`。两个契约面必须保持独立，后续发布流程需要明确各自的包名或合并规则。

Parley 的 WebRTC、WebSocket 和媒体能力，以及 Pier 的 TCP、WebSocket binary-frame
能力属于 service-owned 协议边界。它们可以保留 Protobuf 控制面或自定义协议输入，
但不会被统一 backend 伪装成标准 REST/RPC 生成器。需要执行 custom 生成时，服务仓库必须
提供 `scripts/generate-sdk.sh`，统一 executor 按 target 调用它并隔离输出目录。

## 检查命令

```sh
./ci/check-backends.sh
./ci/check-drift.sh
./ci/probe-tools.sh
```

前两个检查只读取 manifest、backend 目录和 golden matrix。工具探测默认只报告缺失
或版本不匹配，不会安装依赖，也不会执行 SDK 生成。传入 `--strict` 才会把缺失或
版本不匹配作为失败。真实生成必须通过显式
的 executor 调用，并在临时目录生成后再原子替换，避免半成品覆盖现有 SDK。
