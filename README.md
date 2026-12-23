# easywords

一个完全本地运行的记忆卡片应用：**背单词**与**刷题**共用同一套间隔重复内核。
Go 全栈，UI 用 [NSGo](https://nsgo.dev)，同一套代码在桌面跑，也打包成 Android APK。

## 下载

- 🌐 网页介绍与下载：<https://2118505078xyh1.github.io/easywords/>
- ⬇️ 直接下载：见 [Releases](https://github.com/2118505078xyh1/easywords/releases)（Android APK / Windows 安装包）

## 现状（M0–M3 主体完成）

- ✅ 内核（`internal/`）：FSRS-5 调度、复习队列、CSV/JSON 导入器、今日统计、选择题判分、错题集合与每日计数，纯 Go、零 UI 依赖，单测覆盖（72 个）。
- ✅ UI（`app.go`）：三标签页（复习/导入/设置）——
  - **背单词**：四选一——给单词选正确释义（干扰项来自当前词书），答对记 Good、答错记 Again，**不需手动选难度**；
  - **音标 + 发音**：每题显示 IPA 音标（词书自带，缺失时查 CMUdict 转写索引），🔊 按钮可点击发音，换题自动朗读（设置里可关）；
  - **词书选择**：内置四级 4515 / 六级 2220 / 考研 5376 词，也可在「导入」页粘贴自己的词表；
  - **刷题**：题干 + 选项 → 判分反馈（对/错 + 正确答案 + 解析）→ 继续（答对记 Good、答错记 Again）；
  - **导入**：粘贴 CSV/JSON 导入当前卡组（支持选择题 options/answer）；
  - **错题本**：刷题答错自动归集（最近一次评为 Again），可一键"复习错题"（绕过到期限制立即刷）；
  - **统计**：今日复习/新学、连续天数、卡片总数、最近 14 天复习量柱状；
  - **设置**：加减调整每日新卡/复习上限；
  - 多卡组切换、今日进度行（复习/新学/连续天数）、状态持久化到设备。
- ✅ 存档迁移：v1 → v2 自动升级，`migrateData` 有强断言单测。
- ✅ 原生简洁风界面：顶部标题栏 + 分段标签栏 + 白色圆角卡片 + 进度 chips + 语义色。
- ✅ Windows 上直接构建出 **Android arm64 APK**（无需 Mac）与 Windows 安装包。
- ⏳ 真机侧载验证；⏳ 文件选择器导入（当前用粘贴）、按卡组/进度更丰富的统计。

## 目录

```
app.go                     UI 与装配（NSGo 组件 + 持久化）
internal/domain/           核心类型：Card / ReviewState / Rating / Mode
internal/srs/              FSRS-5 间隔重复算法
internal/session/          今日队列：到期复习卡优先，再排新卡
nsgo.yaml                  构建配置（targets、图标、版本）
```

设计原则：`internal/` 不 import NSGo，因此内核可以用纯 `go test ./internal/...`
验证，不需要启动渲染后端。UI 层只负责把内核接到界面上。

## 构建 / 运行

需要 Go 1.27.5+（`nsgo` 会自动下载）与 `nsgo` CLI。

```sh
# 桌面开发（Windows 上直接跑）
nsgo dev -target native

# 出包：Windows + Android arm64
nsgo build

# 产物在 dist/releases/
#   easywords-0.1.0-android-arm64.apk        → 拷到手机侧载安装
#   easywords-0.1.0-windows-x64-setup.exe    → 桌面安装包
```

本机若 `GOTOOLCHAIN=local` 需要放开：`GOTOOLCHAIN=auto nsgo build`。

Android release 签名：`nsgo.yaml` 的 `sign.keystore`；未配置时用 debug 签名（可自测，不可上架）。

## 测试

```sh
go test ./...                 # 内核 + nsgotest 界面测试（72 个）
go test ./internal/...        # 只跑纯逻辑内核
```

## 路线图

- M1：导入 UI、设置 UI —— 已完成（粘贴导入 + 加减设置）。
- M2：刷题模式（选择题判分、解析）—— 已完成基础版；错题本待做。
- M3：错题本、基础统计 —— 已完成；后续可加保持率曲线、主题、中英文切换。
- M3：统计（连续天数、保持率、热力图）、主题与中英文。
- M4：release 签名、版本管理、分发包。

## 许可证

本项目以 [GNU General Public License v3.0](LICENSE) 发布：你可以自由使用、修改和分发，但分发修改后的版本时必须同样以 GPL-3.0 开源。
