# Voice Agent Realtime Translation

一个基于 Go、Gin 和本地 native RTC helper 的实时语音翻译 Demo。
当前仓库已经移除前端代码，只保留 Windows / Linux 可运行的最小后端与终端链路。

## 文档导航

- [设计文档](./docs/设计文档.md)
- [使用文档](./docs/使用文档.md)
- [代码导读](./docs/代码导读.md)
- [后端详细代码走读](./docs/后端详细代码走读.md)

## 项目结构

```text
voice-agent/
├─ backend/                  # Go 后端与 CLI
│  ├─ cmd/                   # mini-tmk-agent CLI 入口
│  ├─ internal/
│  │  ├─ app/               # 运行时装配与服务启动
│  │  ├─ cli/               # serve / stream / transcript / show-config
│  │  ├─ config/            # 配置加载、默认值、语言归一化
│  │  ├─ httpapi/           # HTTP 路由与任务流程编排
│  │  ├─ logging/           # 脱敏日志
│  │  ├─ model/             # 请求、任务、事件、会话状态模型
│  │  ├─ nativertc/         # Windows / Linux helper 生命周期与消息解析
│  │  ├─ rtc/               # RTC Token 生成
│  │  ├─ session/           # 会话状态归并与广播
│  │  ├─ task/              # 内存任务状态
│  │  ├─ transcript/        # 本地音频文件转录
│  │  ├─ translation/       # 语言映射、欢迎语、提示词
│  │  └─ voicechat/         # StartVoiceChat / StopVoiceChat 调用
│  ├─ main.go               # 纯服务入口
│  └─ native/rtc_helper/    # C++ helper 源码与构建脚本
├─ docs/                    # 设计、使用与代码说明
├─ scripts/                 # 环境准备脚本
├─ config.example.json      # 配置模板
└─ config.local.json        # 本地真实配置
```

## 快速启动

1. 在仓库根目录准备 `config.local.json`。
2. 手动下载并解压 RTC SDK 到仓库根目录：
   - Windows: `VolcEngineRTC_Windows_*`
   - Linux / WSL: `VolcengineRTC_QuickStart_Linux_Terminal_*`
3. 运行命令：

Windows:

```powershell
.\mini-tmk-agent.cmd serve
.\mini-tmk-agent.cmd stream --source-lang zh --target-lang en
.\mini-tmk-agent.cmd show-config
```

Linux / WSL:

```bash
./mini-tmk-agent.sh serve
./mini-tmk-agent.sh stream --source-lang zh --target-lang en
./mini-tmk-agent.sh show-config
```

如果要把本地音频文件转录成文本：

```bash
./mini-tmk-agent.sh transcript --file ./demo.wav --output ./demo.txt
```

`stream` 命令会自动完成这条链路：

- 本地启动后端
- 调用 `/api/voice-chat/start`
- 订阅 `/api/voice-chat/stream`
- 在终端里持续渲染字幕、译文和日志

## 当前保留的接口

- `GET /api/health`
- `POST /api/voice-chat/start`
- `POST /api/voice-chat/stop`
- `GET /api/voice-chat/stream`

`/api/config` 和静态页面托管已经移除。

## 支持语言

- `zh`
- `en`
- `ja`
- `es`

后端会根据语言方向自动派生：

- 源语言对应的 `ASRCluster`
- 目标语言对应的 `TTSVoiceType`

## AIVAD

项目支持把 AIVAD 透传到 `StartVoiceChat` 的 `ASRConfig.VADConfig.AIVAD`。

- 配置字段：`asrAIVAD`
- CLI 覆盖参数：`--aivad=true`
- 静音判停参数：`asrSilenceTimeMs` 或 `--silence-ms`
- 默认静音判停已放宽到 `1200ms`，更偏向长句输入

## 验证命令

```bash
cd backend
go test ./...
go build ./...
```

## Linux / WSL 现状

- Windows helper 已验证可正常收远端音频并播放。
- WSL 下的 Linux helper 已验证可以编译、启动、进房、收字幕，也能看到 AI 用户发布音频并订阅成功。
- 但当前 WSL 环境里，Linux helper 的远端音频播放仍不稳定。
- 如果你要验证 Linux 路径，建议优先使用真 Ubuntu 机器。
