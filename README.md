# Voice Agent Realtime Translation

一个基于 Vue 3、TailwindCSS、Gin 和 Go 的实时语音翻译 Demo。  
现在 RTC 已统一下沉到本地 native helper，前端和终端都只负责展示与控制；后端负责任务编排、会话流广播和火山 OpenAPI 调用，并支持中/日/英/西四种语言互相翻译。

## 文档导航

- [设计文档](./docs/设计文档.md)
- [使用文档](./docs/使用文档.md)
- [后端详细代码走读](./docs/后端详细代码走读.md)

## 项目结构

```text
voice-agent/
├─ backend/                  # Gin + Go 后端
│  ├─ internal/
│  │  ├─ config/             # 配置加载、语言归一化与安全配置输出
│  │  ├─ cli/                # CLI 命令解析与启动入口
│  │  ├─ httpapi/            # HTTP 路由、任务流程编排与错误响应
│  │  ├─ logging/            # 敏感信息脱敏
│  │  ├─ model/              # 接口与事件模型
│  │  ├─ nativertc/          # Linux / Windows RTC helper 管理与 TLV 解析
│  │  ├─ session/            # 会话状态归并与 SSE 广播
│  │  ├─ rtc/                # RTC Token 生成
│  │  ├─ transcript/         # 本地音频文件转录
│  │  ├─ task/               # 内存任务状态管理
│  │  ├─ translation/        # 语言映射、ASR/TTS 选择、提示词
│  │  └─ voicechat/          # 火山 StartVoiceChat / StopVoiceChat 调用
│  ├─ cmd/                   # mini-tmk-agent CLI
│  ├─ native/rtc_helper/     # Linux / Windows RTC helper 源码与构建脚本
│  └─ main.go                # 可选的纯服务入口
├─ docs/                     # 设计与使用文档
├─ frontend/                 # Vue 3 + TailwindCSS 前端
│  └─ src/
│     ├─ composables/        # 页面状态与会话流逻辑
│     ├─ lib/                # API、类型与状态归并
│     ├─ App.vue             # 单页控制台
│     └─ style.css           # 页面样式
├─ config.example.json       # 配置模板
└─ config.local.json         # 本地真实配置
```

## 快速启动

1. 在仓库根目录准备 `config.local.json`，按真实火山配置填写参数。
2. 如果你要使用当前这套 native RTC 路径：
   - Linux / WSL 默认优先查找 `VolcengineRTC_QuickStart_Linux_Terminal_*`
   - Windows 默认优先查找 `VolcEngineRTC_Windows_*`
   - 也可以通过 `config.local.json` 里的 `rtcRuntime` 或 CLI 参数 `--rtc-runtime` 指定 `auto / linux / windows`
   - SDK 不随仓库提交，请手动下载后解压到仓库根目录
   - 官方下载入口：[VolcEngine RTC SDK 下载](https://www.volcengine.com/docs/6348/75707?lang=zh)
3. 启动后端：

```bash
cd backend
go run .
```

也可以直接用 CLI 只启动后端服务：

```bash
./mini-tmk-agent.sh serve
```

如果你想启动一整套交互式会话，可以这样跑：

```bash
./mini-tmk-agent.sh stream --source-lang zh --target-lang en --ui terminal
```

如果你想把本地音频文件转录成文本文件，可以这样跑：

```bash
./mini-tmk-agent.sh transcript --file ./demo.wav --output ./demo.txt
```

或者打开 Web 工作台：

```bash
./mini-tmk-agent.sh stream --source-lang zh --target-lang en --ui web
```

当前支持的语言代码：

- `zh`
- `en`
- `ja`
- `es`

后端会根据源语言自动选择对应的 ASR Cluster：

- `zh -> volcengine_streaming`
- `en -> volcengine_streaming_en`
- `ja -> volcengine_streaming_ja`
- `es -> volcengine_streaming_es_mx`

目标语言会自动选择对应的 `ttsVoiceType`：

- `zh -> zh_female_qingxinnvsheng_uranus_bigtts`
- `en -> en_male_tim_uranus_bigtts`
- `ja -> multi_female_sophie_conversation_wvae_bigtts`
- `es -> multi_female_maomao_conversation_wvae_bigtts`

`transcript` 命令会调用火山录音文件识别接口：

- `--output` 为 `.json` 时，落完整识别结果
- 其他扩展名默认落纯文本转录
- 如果未填写 `--output`，默认会在音频文件旁边生成同名 `.txt`

如果你更习惯 Go 命令，也可以这样：

```bash
cd backend
go run ./cmd/mini-tmk-agent
```

4. 启动前端：

```bash
cd frontend
npm install
npm run dev
```

默认情况下，前端会把 `/api` 代理到 `http://localhost:8090`。页面不再直接接入 RTC，而是通过 SSE 消费后端统一广播的会话状态。

仓库已经移除了旧的“前端直连 RTC”链路：

- 浏览器不再请求 `/api/rtc/token`
- 浏览器不再向 `/api/voice-chat/events` 回传字幕
- RTC SDK 只保留在本地 native helper 中

补充说明：

- `VolcEngineRTC_Windows_*` 和 `VolcengineRTC_QuickStart_Linux_Terminal_*` 都属于第三方 SDK / 官方 Demo 包
- 当前仓库不会跟踪这两类目录，首次运行前请按上面的官方下载入口手动放到仓库根目录

## Linux / WSL 现状

- Windows helper 已验证可正常收远端音频并播放。
- WSL 下的 Linux helper 已验证可以编译、启动、进房、收字幕，也能看到 AI 用户发布音频并订阅成功。
- 但在当前 WSL 环境里，Linux helper 没有稳定收到 `first remote audio frame received`，因此远端音频播放暂不可靠。
- 如果你要验证 Linux 路径，建议优先使用真 Ubuntu 机器，而不是把 WSL 结果直接等同于 Linux 真机结论。

## AIVAD 开关

项目已经支持把 AIVAD 透传到 `StartVoiceChat` 的 `ASRConfig.VADConfig.AIVAD`。

- 配置文件字段：`asrAIVAD`
- CLI 覆盖参数：`--aivad=true`
- 静音判停参数：`asrSilenceTimeMs` 或 `--silence-ms`

## 验证命令

后端：

```bash
cd backend
go test ./...
go build ./...
```

前端：

```bash
cd frontend
npm run test
npm run build
```
