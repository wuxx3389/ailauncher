#!/bin/bash
# ailauncher 手机端（APK）构建脚本 —— 纯原生 View UI（无 WebView / 无 HTML）
set -e
cd "$(dirname "$0")"
ROOT=$(pwd)
BT=${BT:-/root/android-sdk/build-tools/34.0.0}
PLAT=${PLAT:-/root/android-sdk/platforms/android-34/android.jar}
APK=$ROOT/apk
OUT=$ROOT/dist
mkdir -p "$OUT"

echo "==> 编译 Go 内核（android/arm64）"
(cd core && GOOS=android GOARCH=arm64 CGO_ENABLED=0 GOFLAGS=-mod=mod \
  go build -trimpath -ldflags "-s -w" -o "$APK/assets/ailauncher" .)

echo "==> 打包资源与清单"
rm -rf "$APK/out" && mkdir -p "$APK/out"
"$BT/aapt2" compile --dir "$APK/res" -o "$APK/out/res.zip"
"$BT/aapt2" link -o "$APK/out/base.apk" -I "$PLAT" \
  --manifest "$APK/AndroidManifest.xml" -A "$APK/assets" "$APK/out/res.zip" --java "$APK/out"

echo "==> 编译 Java 原生 UI"
javac -nowarn -source 8 -target 8 -classpath "$PLAT" -d "$APK/out" \
  "$APK/out/com/ailauncher/R.java" "$APK/src/com/ailauncher/MainActivity.java" 2>/dev/null
"$BT/d8" --min-api 24 --output "$APK/out" "$APK"/out/com/ailauncher/*.class

echo "==> 合并 dex / 对齐 / 签名"
cd "$APK/out"
rm -f base2.apk aligned.apk
cp base.apk base2.apk && zip -qj base2.apk classes.dex
"$BT/zipalign" -f 4 base2.apk aligned.apk
if [ ! -f "$ROOT/ailauncher.keystore" ]; then
  keytool -genkeypair -keystore "$ROOT/ailauncher.keystore" -alias ailauncher \
    -keyalg RSA -keysize 2048 -validity 10000 \
    -storepass ailauncher -keypass ailauncher -dname "CN=ailauncher" >/dev/null 2>&1
fi
"$BT/apksigner" sign --ks "$ROOT/ailauncher.keystore" --ks-pass pass:ailauncher \
  --key-pass pass:ailauncher --out "$OUT/ailauncher-1.2.apk" aligned.apk

ls -lh "$OUT/ailauncher-1.2.apk"
"$BT/aapt2" dump badging "$OUT/ailauncher-1.2.apk" 2>/dev/null | head -3
