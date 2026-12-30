# 14 个中台服务接入

每个服务都维护自己的 SDK 包和契约源，中心 SDK Generator 只负责统一策略、生成计划和可复现的生成后端。

| 服务 | 契约 | 传输 | 目标 SDK | 本地目录检查 |
| --- | --- | --- | --- | --- |
| atoll | OpenAPI | HTTP/REST | Go、TypeScript、Swift、Kotlin | `atoll/sdk` |
| beacon | OpenAPI | HTTP/REST | Go、TypeScript、Swift、Kotlin | `beacon/sdk` |
| bell | Protobuf | Connect、gRPC、HTTP/JSON | Go、TypeScript、Swift、Kotlin | `bell/sdk` |
| berth | Protobuf | Connect、gRPC、HTTP/JSON | Go、TypeScript、Swift、Kotlin | `berth/sdk` |
| coffer | OpenAPI | HTTP/REST | Go、TypeScript、Swift、Kotlin | `coffer/sdk` |
| crate | Protobuf | Connect、gRPC、HTTP/JSON | Go、TypeScript、Swift、Kotlin | `crate/sdk` |
| lark | Protobuf | Connect、gRPC、HTTP/JSON | Go、TypeScript、Swift、Kotlin | `lark/sdk` |
| mast | Mixed | Connect、gRPC、HTTP/REST | Go、TypeScript、Swift、Kotlin | `mast/sdk` |
| murmur | Protobuf | Connect、gRPC、HTTP/JSON | Go、TypeScript、Swift、Kotlin | `murmur/sdk` |
| parley | Protobuf + realtime custom | gRPC、HTTP、WebSocket | Go、TypeScript、Swift、Kotlin | `parley/sdk` |
| pier | Custom binary-frame | TCP、WebSocket | Go、TypeScript、Swift、Kotlin | `pier/sdk` |
| till | Protobuf | Connect、gRPC、HTTP/JSON | Go、TypeScript、Swift、Kotlin | `till/sdk` |
| ward | Protobuf | Connect、gRPC、HTTP/JSON | Go、TypeScript、Swift、Kotlin | `ward/sdk` |
| weir | OpenAPI | HTTP/REST | Go、TypeScript、Swift、Kotlin | `weir/sdk` |

## 接入方式

先在 `luminyra/sdk-generator` 仓库发布包含 Generator 和 reusable workflow 的提交或版本标签，再执行：

```sh
sdk-generator/ci/rollout-services.sh check
sdk-generator/ci/rollout-services.sh install --ref <immutable-commit-sha>
# 只生成并审阅 14 个模板，不修改服务仓库
sdk-generator/ci/rollout-services.sh install --ref <immutable-commit-sha> --dry-run
```

安装命令会逐个检查契约源和 `sdk/` 目录，并把同一个完整 commit SHA 同时写入 reusable workflow 的 `uses` 引用和 `generator-ref` 输入，同时写入服务名 `service` 输入。这样每个调用方在自己的工作区中会执行 public-method drift 检查。安装命令覆盖 14 个服务的 `.github/workflows/sdk-generator.yml`。已有 Workflow 默认不会被覆盖，只有明确传入 `--force` 才会替换。

在中心提交尚未发布时，不应把占位符或 `main` 写入服务仓库。这样可以避免 CI 看似接入但无法解析 reusable workflow。

## 生成边界

- Protobuf 服务从 Buf 描述的 Proto 契约生成 Go、Connect、gRPC、HTTP/JSON 以及目标语言 SDK。
- OpenAPI 服务只生成 REST SDK，不从 OpenAPI 反推不存在的 RPC。
- Mast 的 OpenAPI edge 和 Proto control plane 作为两个输入面保留。
- Parley 的 WebRTC、WebSocket 和媒体协议继续由专用 runtime 负责。
- Pier 的 binary-frame 协议需要专用 codec 和兼容性测试。
- 每个服务独立发布 SDK，中心项目不输出包含全部业务的超级 SDK。
