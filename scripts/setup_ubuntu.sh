#!/usr/bin/env bash

set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
  echo "请使用 sudo 运行: sudo bash scripts/setup_ubuntu.sh"
  exit 1
fi

if ! command -v apt-get >/dev/null 2>&1; then
  echo "当前脚本仅支持 Ubuntu/Debian 系的 apt-get 环境。"
  exit 1
fi

ARCH="$(dpkg --print-architecture)"
if [[ "${ARCH}" != "amd64" ]]; then
  echo "警告: 当前架构是 ${ARCH}，官方 Linux RTC SDK 通常优先提供 x86_64/amd64。"
fi

echo "[1/5] 更新 apt 索引..."
apt-get update

echo "[2/5] 安装基础构建工具..."
apt-get install -y \
  build-essential \
  cmake \
  pkg-config \
  git \
  curl \
  wget \
  unzip \
  ca-certificates \
  jq

echo "[3/5] 安装 RTC 常见系统依赖..."
apt-get install -y \
  libgl1-mesa-dev \
  libpulse-dev \
  libva2 \
  libasound2-dev

echo "[4/5] 安装常用联调工具..."
apt-get install -y \
  pulseaudio-utils \
  alsa-utils

echo "[5/5] 打印环境信息..."
echo "Kernel: $(uname -srmo)"
echo "Arch: ${ARCH}"
echo "glibc: $(ldd --version 2>/dev/null | head -n 1 || echo 'unknown')"

cat <<'EOF'

Ubuntu 基础依赖已安装完成。

后续还需要你手动准备：
1. Go 1.25.x
2. Node.js 20+（仅 Web 前端需要）
3. Linux 版 VolcEngine RTC SDK
4. 项目根目录下的 config.local.json
5. 火山侧的 RTC / OpenAPI / ASR / TTS / LLM 凭证

说明：
- 这个脚本只负责系统层依赖，不会替你安装 Go / Node，也不会下载 RTC SDK。
- 如果这台 Ubuntu 没有麦克风或音频服务，后续即使代码改好，实时采集仍然可能失败。

EOF
