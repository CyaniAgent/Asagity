# 音频资源转换规范（Audio Assets Pipeline）

> 状态：**活跃**（2026-11-29）
> 工具：[`scripts/audio_assets.py`](../scripts/audio_assets.py) — Python 3 标准库单文件，转换时唯一外部依赖为 ffmpeg（需含 `libopus`）
> 资源目录：[`web/public/sounds/`](../web/public/sounds/)
> 消费方：[`web/src/stores/soundManager.ts`](../web/src/stores/soundManager.ts)、[`web/src/stores/music.ts`](../web/src/stores/music.ts)
> 脚本的运行时输出、帮助文本与代码注释均为**美式英语**；本文档继续用中文说明。

## 1. 背景与格式选型

### 1.1 历史与现状

项目初始有 **36 个 WAV** 提示音 + 1 个音乐测试文件，全部为 **44.1kHz / 16-bit / 立体声 PCM**
（个别为 48kHz），合计约 17.7 MB。迁移后提示音统一为 `.webm` (Opus)，总量降至约 1.7 MB。
音乐测试素材已由用户从 `MusicTest.mp3` 更换为 `MusicTest.webm`，`music.ts` 的 4 处 URL 同步更新。

提示音播放链路是 `fetch → decodeAudioData`，音乐播放器则走 `<audio>` 流式播放：

```text
提示音: fetch(url) -> ArrayBuffer -> AudioContext.decodeAudioData() -> AudioBuffer
音乐:   new Audio(url) -> 流式播放
```

### 1.2 Opus vs AAC

| 维度 | WebM / Opus | AAC / M4A |
|---|---|---|
| 同码率音质 | 低码率优势明显；192kbps 对提示音已接近听感无损 | 同码率略逊，短音效尤甚 |
| 编码延迟 | 帧长 2.5–20ms，pre-skip 极短，点按即响 | 1024–2048 样本 encoder delay + priming，短音效起音被抹糊 |
| 浏览器支持 | Chrome/Edge/Firefox 全支持，Safari 17.4+ 支持 WebM/Opus | 兼容好但无音质/延迟优势 |
| 容器 | WebM 比 Ogg 略大，但 Safari 对 WebM 支持更好 | M4A 头部中等 |

**结论：统一使用 `.webm` (Opus)，立体声。** AAC 的唯一优势是旧版 Safari 兼容，2026 年已不成立。

> ffmpeg 实际参数为 `-c:a libopus -vbr on`，默认追加 `-b:a 192k`（目标平均码率，VBR，非严格 CBR）。
> 可通过 `--bitrate` 调整，`original` 则完全省略 `-b:a`，由 libopus 自行决定码率。

## 2. 资源目录约定

```text
web/public/sounds/
├── AyaxYuna/                  # 角色提示音（ca / ace / tap_* …）
│   ├── meet/                  # 铃声
│   └── Voiceroom/Ringtones/   # 语音房铃声
├── System/                    # 系统提示音（Error / NoteSent / Warning …）
│   ├── Elastic/               # 任务流提示音
│   └── Voiceroom/             # 语音房事件音（摄像头/麦克风/连接/共享…）
├── MusicTest.webm             # 音乐播放器测试素材（不参与转换）
└── System/preload.mp3         # MP3 提示音样例（可参与转换）
```

- 转换工具**递归扫描整个目录树**，新增到任意层级的 `.wav` / `.mp3` 都会被发现，**无白名单、无路径硬编码**。
- **排除规则**：文件名为 `MusicTest.mp3` 的素材一律跳过（按 basename 匹配，任意层级生效），
  音乐测试文件走流式播放、不参与转换。当前该文件已改为 `MusicTest.webm`，本身也不在转换源格式内。
- 输出为**同目录、同 basename、`.webm` 扩展名**。

## 3. 工具命令

在项目根目录执行（输出为美式英语）：

| 命令 | 作用 |
|---|---|
| `python scripts/audio_assets.py check` | 校验音频文件格式（RIFF/WAVE、EBML+OpusHead、MP3 头）与代码引用完整性 |
| `python scripts/audio_assets.py manifest` | 生成/刷新 SHA-256 资源清单 `scripts/audio-assets.manifest.json` |
| `python scripts/audio_assets.py convert` | **预览**转换计划（dry-run，不写文件） |
| `python scripts/audio_assets.py convert --apply` | 执行转换（递归、默认 192kbps 立体声），详见 §4 |
| `python scripts/audio_assets.py verify` | 复核格式、引用、清单哈希差异、迁移残留 |

`convert` 选项：

| 选项 | 默认 | 说明 |
|---|---|---|
| `--apply` | 关闭 | 不加则只预览。**写入操作必须显式确认** |
| `--bitrate {num}k / original` | `192k` | 目标码率，如 `96k`、`256k`；`original` 省略 `-b:a`，用 libopus 默认码率。非法值报参数错误并 exit 2 |
| `--frame-duration` | `20` | Opus 帧长（ms），可选 2.5 / 5 / 10 / 20 |
| `--no-overwrite` | 关闭（即默认覆盖） | 同名 `.webm` 已存在时跳过而不覆盖 |
| `--keep-wav` | 关闭（即默认删除） | 转换成功后保留源 `.wav` / `.mp3` |
| `--nometa` | 关闭 | **只跳过 SHA-256 清单刷新**；registry 改写、引用安全校验、删除源文件照常执行 |
| `--root` | 项目根 | 指定项目根目录，可写在子命令前或后 |

> 声道固定立体声；旧的 `--mono` / `--mono-bitrate` / `--rewrite-registry` 已移除。

## 4. 转换机制（`convert --apply`）

执行顺序是**严格铁律**，不可调整：

```text
1. 递归扫描 web/public/sounds/ 及所有子目录 -> 收集每一个 .wav 与 .mp3（排除 MusicTest.mp3）
2. 逐个调用 ffmpeg 转为同名 .webm（libopus、立体声、码率按 --bitrate）
3. 校验输出：EBML 头 + OpusHead + 体积下限；无效则删除坏输出并计入失败
4. 全部成功后，自动把 soundRegistry 中命中的 .wav / .mp3 路径改为 .webm
5. 重新扫描 web/src 全部源码引用，确认无任何代码仍引用待删源文件
6. 仅对未被引用者，删除源 .wav / .mp3（失败文件、被引用文件一律保留）
7. 自动刷新 SHA-256 清单（--nometa 时跳过此步）
```

**第 4→5→6 步的顺序是安全核心**：若先删源文件再改 registry，或 registry 改写未命中
（例如源码用单引号而替换逻辑只认双引号），应用会指向已删除的文件导致提示音全部失效。
因此第 5 步使用与 `check` 相同的引用解析器（识别 `"..."`、`'...'`、反引号三种写法，且同时检查 `.wav` 与 `.mp3`），
发现残留引用即**拒绝删除该文件并报错退出**。

### 4.1 失败语义

- 单个文件转换失败：计入错误，**保留其源文件**，不影响其他文件；退出码 1。
- 引用安全校验失败：**不删除**对应源文件，WebM 仍保留，registry 可能已部分更新；退出码 1。
- 缺少 ffmpeg 或无 `libopus` 编码器：立即退出码 2，不做任何改动。
- `--bitrate` 非法（非 `{num}k` 且非 `original`）：argparse 参数错误，exit 2。
- `--keep-wav`：仅跳过第 6 步，registry 与清单照常更新。
- `--nometa`：仅跳过第 7 步，第 4/5/6 步安全流程完全不变。之后可单独运行 `manifest` 补刷。

## 5. 标准作业流程（SOP）

```bash
# 0. 前置：ffmpeg（含 libopus）必须在 PATH 中
ffmpeg -encoders | findstr libopus

# 1. 转换前体检
python scripts/audio_assets.py check

# 2. 预览转换计划（确认发现数量、码率与路径）
python scripts/audio_assets.py convert
python scripts/audio_assets.py convert --bitrate 96k      # 自定义码率
python scripts/audio_assets.py convert --bitrate original # 不指定码率

# 3. 执行转换（递归转换 + 删源文件 + 改 registry + 刷清单）
python scripts/audio_assets.py convert --apply

# 4. 复核
python scripts/audio_assets.py verify
```

新增提示音（`.wav` 或 `.mp3`）时，只需丢进 `web/public/sounds/` 任意层级，重跑步骤 2–4。
若暂不更新清单，用 `convert --apply --nometa`，之后单独运行 `manifest`。

> 注意：`--nometa` 后 `verify` 会把新增的 `.webm` 报为 `file not recorded in manifest`（WARN），
> 属预期行为，补刷清单即可消除。

## 6. 验证记录

用 stub ffmpeg 与临时夹具完成验证（2026-11-29，脚本输出已全英文化）：

| 场景 | 预期 | 结果 |
|---|---|---|
| `--bitrate 96k` | ffmpeg 参数含 `-b:a 96k`；WAV + MP3 均转换 | ✅ |
| `--bitrate original` | ffmpeg 参数**不含** `-b:a` | ✅ |
| 默认（不传 `--bitrate`） | ffmpeg 参数含 `-b:a 192k` | ✅ |
| `--bitrate abc` | argparse 报错，exit 2 | ✅ |
| `MusicTest.mp3` 排除 | 任意层级均跳过，源文件保留 | ✅ |
| 单引号引用（替换逻辑不命中） | 安全校验拦截，拒绝删除，exit 1 | ✅ |
| `--apply` 端到端 | WebM 保留、源文件删除、registry 改写、清单刷新 | ✅ |
| 真实仓库 `check` / `verify` | 0 ERROR（仅孤立资源 WARN） | ✅ |
| 脚本帮助 / 运行时输出 | 全美式英语 | ✅ |

## 7. 已知问题与待办

| 项 | 状态 | 说明 |
|---|---|---|
| 音乐测试素材已换格式 | ✅ 已完成（2026-11-29） | `MusicTest.mp3` → `MusicTest.webm`，`music.ts` 4 处 URL 同步改为 `.webm` |
| 孤立资源 | 📋 待确认 | 多数为 `AyaxYuna/` 下的点击音与铃声，无代码引用；`check --show-orphans` 查看全部 |
| 跨浏览器冒烟测试 | 📋 待做 | 项目已有 Playwright，建议补一条验证 `decodeAudioData` 播放 WebM/Opus 的用例 |
| `MusicTest.webm` 流式播放兼容 | 📋 待验 | 音乐播放器用 `<audio>`，Safari 17.4+ 支持 WebM/Opus，建议真机确认 |

## 8. 故障排查

下表「现象」列为脚本的**英文原文**输出：

| 现象（脚本输出） | 原因 | 处理 |
|---|---|---|
| `ffmpeg not found` | PATH 中没有 ffmpeg | 安装（如 `winget install Gyan.FFmpeg`） |
| `current ffmpeg build has no libopus encoder` | ffmpeg 构建裁剪过 | 换带 libopus 的完整构建 |
| `refusing to delete still-referenced source` | registry 改写未命中（引号风格/路径不同） | 检查该引用源码，手动对齐为双引号或修正路径后重跑 |
| `manifest entry missing on disk` / `file not recorded in manifest` | 手删/手改音频文件，或用了 `--nometa` | 重跑 `manifest`，或执行 `convert --apply` 走完整流程 |
| `invalid bitrate '...'` | `--bitrate` 值格式不对 | 用 `{num}k`（如 `192k`）或 `original` |
| `no WAV or MP3 source files found` | 没有可转换的源格式 | 确认文件后缀为 `.wav` / `.mp3`，且未全部转成 `.webm` |
| Windows 控制台乱码 | 终端编码问题 | 脚本已强制 UTF-8 输出；必要时设 `PYTHONIOENCODING=utf-8` |
