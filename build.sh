#!/bin/bash
# ailauncher v1.2 一键构建：Linux amd64 + Windows x64
# 注意：刻意不使用 UPX 加壳——云沙箱（微步云等）会把加壳后的解壳行为
# 判为「可疑加壳 / Unpacked Shellcode」导致报毒（v1.1 实测）。
# Windows 用 -H windowsgui 隐藏控制台黑框（v1.1 实测问题）。
set -e
cd "$(dirname "$0")/core"
VER=1.2
OUT=../dist
mkdir -p $OUT

echo "==> 编译 Linux amd64"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -ldflags "-s -w" -trimpath -o "$OUT/ailauncher-$VER-linux-amd64" .
echo "==> $OUT/ailauncher-$VER-linux-amd64 ($(du -h $OUT/ailauncher-$VER-linux-amd64 | cut -f1))"

echo "==> 编译 Windows x64（-H windowsgui 无控制台黑框）"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -ldflags "-s -w -H windowsgui" -trimpath -o "$OUT/ailauncher-$VER-win64-unsigned.exe" .
echo "==> $OUT/ailauncher-$VER-win64-unsigned.exe ($(du -h $OUT/ailauncher-$VER-win64-unsigned.exe | cut -f1))"

echo "==> 完成。发布前请用 osslsigncode 以 wuxx3389 证书签名（见 README）。"
