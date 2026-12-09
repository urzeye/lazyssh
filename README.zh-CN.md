<div align="center">
  <img src="./docs/logo.svg" alt="lazyssh logo" width="108" />
  <h1>lazyssh</h1>
  <p><strong>面向多文件 OpenSSH 配置、Dotfiles 与日常隧道管理的终端键盘流 SSH 管理器与 Headless CLI。</strong></p>
  <p>
    <a href="README.md">English</a> · 简体中文
  </p>
  <p>
    <a href="https://github.com/urzeye/lazyssh/releases"><img src="https://img.shields.io/github/v/release/urzeye/lazyssh?style=flat-square&color=10b981" alt="GitHub release" /></a>
    <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/urzeye/lazyssh?style=flat-square&color=0284c7" alt="Go Version" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/github/license/urzeye/lazyssh?style=flat-square&color=334155" alt="License" /></a>
    <a href="https://github.com/urzeye/lazyssh/actions/workflows/go.yml"><img src="https://img.shields.io/github/actions/workflow/status/urzeye/lazyssh/go.yml?branch=main&style=flat-square" alt="Build Status" /></a>
    <a href="https://github.com/urzeye/lazyssh/releases"><img src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20Windows-475569?style=flat-square" alt="Platform" /></a>
  </p>
  <p>
    <a href="#核心功能">核心功能</a> ·
    <a href="#界面一览">界面一览</a> ·
    <a href="#安装">安装</a> ·
    <a href="#命令行用法">命令行</a> ·
    <a href="#headless-cli脚本与-ai-agent">Headless CLI</a> ·
    <a href="#managed-模式dotfiles-工作流">Managed 模式</a> ·
    <a href="#快捷键速查">快捷键</a> ·
    <a href="#安全说明">安全</a>
  </p>
  <br />
  <img src="./docs/preview-main.png" alt="lazyssh Managed 模式主界面，展示多文件主机列表、标签、详情与活跃会话" width="920" />
</div>

> [!NOTE]
> 本项目是 [Adembc/lazyssh](https://github.com/Adembc/lazyssh) 的独立维护分支。原仓库已停止活跃维护，本分支持续演进，重点补齐了多文件 `Include` 树解析、Dotfiles 友好托管写入、OpenSSH 语义级安全编辑、日常 SSH / SFTP / SCP 工作流，以及面向脚本与 AI Agent 的无头 JSON CLI。感谢原作者 [Adembc](https://github.com/Adembc) 的原始设计与基础代码。

---

## 核心功能

### 原生多文件 OpenSSH 与 Dotfiles 支持
- **递归解析 `Include` 树**：按 OpenSSH 生效顺序递归展开 `Include`（支持 `~`、基于 `~/.ssh` 的相对路径、`~/.ssh/config.d/*.conf` 通配符以及 OrbStack/Colima 自动生成的配置），安全尊重 `Match` 指令边界。
- **继承生效值与局部编辑分离**：按 OpenSSH 首次匹配规则展示主机从 `Host *` 与通配块（如 `Host lab-*`）继承后的最终参数；编辑（`e`）与克隆（`C`）仅读取主机块自身的显式指令，绝不把 `Host *` 默认值烘焙写回单个主机。
- **Managed 托管模式（`--managed-mode`）**：从根配置读取完整主机树，所有新增、修改和删除仅写入本地受管文件（默认 `~/.ssh/config.local`），不污染纳入 Git 管理的根 dotfiles。
- **来源标记与多块拆分保护**：可写单块主机显示 `🏠`；只读主机（来自外部引入、`--ssh-config-readonly`，或跨多个 `Host` 块拆分的别名，如共享 `Host prod staging` 加独立块）显示 `🔗` 并自动防误改误删。拆分主机自动展开为独立条目，仍支持直连、查看与克隆（`C`）。
- **原子软链安全写入与隔离备份**：
  - 同目录临时文件 + `os.Rename` 原子替换并固定权限 `0600`，自动保留软链接（含悬空软链目标）并兼容 Windows CRLF 配置不炸空行。
  - 备份统一隔离在 `~/.lazyssh/backups/`（按目标文件路径哈希区分，彻底避免被 `Include config.*` / `Include config.d/*` 误加载）：保留首次基线 `<文件名>-<hash>.original.backup` 与最近 10 份滚动备份 `<文件名>-<hash>-<unix-ms>-lazyssh.backup`。
  - 新增主机自动插入匹配的通配符默认块之前；家目录内 `IdentityFile` 自动归一化为 `~/.ssh/...`（含空格路径自动加引号）；保留带引号模式与否定模式（`Host !foo`）。
- **本地状态与 SSH 配置完全解耦**：标签、置顶、连接统计存在 `~/.lazyssh/metadata.json`；排序与主题偏好存在 `~/.lazyssh/settings.json`；备份存在 `~/.lazyssh/backups/`；日志存在 `~/.lazyssh/lazyssh.log`。修改标签不会改写 SSH 配置。

### 高效日常终端工作流
- **模糊排序搜索与瞬切焦点**：跨别名、主机名/IP、用户名与标签综合打分排序；`0` / `/` 呼出搜索栏，`1` / `2` 直达主机列表与详情面板，全程 `j`/`k` 移动与滚动。
- **原生 OpenSSH、SFTP 与 SCP**：
  - `Enter` 直接调用系统 `ssh` 并保留原生终端 I/O；连接失败（`exit 255`）时暂停等待回车，便于完整查看报错。
  - `F` 使用当前 `-F` 根配置直接拉起系统 `sftp`。
  - `P` 打开交互式 SCP 上传/下载命令生成器，支持实时预览与可选 `Legacy SCP (-O)` 远端转义。
  - `c` 复制完整独立 `ssh` 命令；`h` 复制主机地址。
- **快捷建机与导入**：
  - `a` 打开五标签页编辑器（`Basic` / `Conn` / `Fwd` / `Auth` / `Adv`），宽屏附带字段上下文说明与本地私钥 / `known_hosts` 自动补全。`Host/IP` 可留空，24 个下拉框均无损保留非枚举合法 OpenSSH 值，`SetEnv` 支持空格+引号分词（如 `NO_PROXY=localhost,127.0.0.1 ENV=production`）。
  - `C` 一键克隆任意主机（含只读或多块拆分主机）到可编辑预填表单。
  - `v` 本地安全解析剪贴板中的 `ssh` 命令或 `ssh://` URI 填入表单，绝不执行任何命令。
- **端口转发、TCP Ping、活跃会话与双主题**：
  - `f` / `x` 交互式创建本地（`-L`）、远程（`-R`）或动态 SOCKS5（`-D`）转发（兼容 Unix Domain Socket），带启动失败探活与一键停止。
  - `g` 通过 `ssh -G -F <config>` 解析真实目标地址并发起 TCP 连通性测速。
  - **活跃会话（Active Sessions）** 每 10 秒低开销自动刷新（macOS 使用 `kern.procargs2` 精确读参数，Linux 读 `/proc`，Windows 用 `Toolhelp32` 快速检测避免空轮询拉起 PowerShell）。
  - `T` 随时切换精心调校的 **深色 / 浅色** 主题并自动持久化。
- **面向脚本与 AI Agent 的 Headless CLI**：提供 10 个非交互子命令（`list`、`show`、`ping`、`sessions`、`import`、`add`、`edit`、`remove`、`tag`、`pin`），支持紧凑 `--json` 输出与 `--dry-run` 预检，完整继承只读、受管模式、多块拆分、`Match` 边界与隔离备份护栏。

---

## 界面一览

### 浅色主题与模糊搜索
随时按 `T` 切换主题，按 `/` 或 `0` 对别名、地址、用户与标签实时模糊筛选（`Enter` 保留筛选聚焦列表，`Esc` 清空并收起）。

<p align="center">
  <img src="./docs/preview-search-light.png" alt="lazyssh 浅色主题与折叠模糊搜索栏" width="880" />
</p>

### 五标签页主机编辑器与上下文帮助
按 `a` 新增或 `e` 编辑可写主机，跨五个结构化标签页提供实时校验、本地路径补全与内联 OpenSSH 指令文档。

<p align="center">
  <img src="./docs/preview-editor.png" alt="lazyssh 五标签页主机编辑器与右侧字段帮助" width="880" />
</p>

### SCP 命令生成器
在任意主机（含只读模式）按 `P`，自动带上当前 `-F` 根配置生成安全可复制的 `scp` 命令，支持切换上传/下载、递归目录与 `-O` 兼容模式。

<p align="center">
  <img src="./docs/preview-scp.png" alt="lazyssh 交互式 SCP 命令生成器" width="760" />
</p>

---

## 安装

### Homebrew（macOS & Linux）

```bash
brew install urzeye/tap/lazyssh
lazyssh --version
```

> 使用 Homebrew 6+ 时，若首次提示未信任第三方 tap，执行一次 `brew trust urzeye/tap`（或 `brew trust --cask urzeye/tap/lazyssh`）后再运行 `brew install` 即可。

升级到最新版本：

```bash
brew upgrade urzeye/tap/lazyssh
```

### mise

```bash
mise use -g github:urzeye/lazyssh@latest
lazyssh --version
```

固定指定版本：

```bash
mise use -g github:urzeye/lazyssh@v2026.12.9
```

### 预编译二进制与 Linux 安装包

前往 [GitHub Releases](https://github.com/urzeye/lazyssh/releases) 下载对应平台压缩包，解压后将 `lazyssh`（Windows 为 `lazyssh.exe`）放入 `PATH`：

| 操作系统 | 架构 | 格式 |
|---|---|---|
| macOS | `arm64`、`x86_64` (amd64) | `.tar.gz` |
| Linux | `x86_64` (amd64)、`arm64`、`i386`、`armv6` | `.tar.gz`、`.deb`、`.rpm` |
| Windows | `x86_64` (amd64)、`arm64`、`i386` | `.zip` |

### 从源码编译

需要 Go 1.24.6+。

```bash
git clone https://github.com/urzeye/lazyssh.git
cd lazyssh

make build     # 编译输出 ./bin/lazyssh
make install   # 安装到 GOBIN
```

---

## 命令行用法

```bash
# 启动交互式 TUI（默认读取 ~/.ssh/config）
lazyssh

# 启动时直接预填模糊过滤词并聚焦列表
lazyssh prod
lazyssh --filter dev

# 当过滤词与子命令同名时消歧（如 list、ping）
lazyssh -f list
lazyssh -- list

# 不打开 TUI，直接连接精确匹配的别名（完整透传 ssh 退出码）
lazyssh -c api-prod-01
lazyssh -c list

# SSH 或 SFTP 会话结束后自动退出 lazyssh
lazyssh --exit-after-session

# 指定自定义根配置文件并直连
lazyssh --sshconfig ~/.ssh/work_config -c bastion-eu

# 只读模式（禁止修改配置文件和标签）
lazyssh --ssh-config-readonly
LAZYSSH_SSH_CONFIG_READONLY=1 lazyssh

# 非交互 JSON 查询（完整用法见下方 Headless CLI 章节）
lazyssh list prod --json
```

### 参数一览

全局持久化参数（`--sshconfig`、`--managed-mode`、`--managed-sshconfig`、`--ssh-config-readonly`、`--json`）对所有子命令均生效，放在子命令前或后均可。

| 参数 | 作用范围 | 环境变量 / 默认值 | 说明 |
|---|---|---|---|
| `[filter]` / `-f, --filter` | 根命令 | `""` | 启动 TUI 时预填模糊过滤词（不可与 `--connect` 共用；若过滤词与子命令同名，使用 `-f <词>` 或 `-- <词>`） |
| `-c, --connect` | 根命令 | `""` | 直接连接精确匹配的主机别名（含多别名行中的次要别名），不打开 TUI |
| `--exit-after-session` | 根命令 | `false` | 所选 SSH 或 SFTP 会话结束后自动退出 |
| `--sshconfig` | 全局持久化 | `~/.ssh/config` | 根 SSH 配置文件路径，同时作为 `ssh`/`sftp`/`scp` 的 `-F` 参数 |
| `--managed-mode` | 全局持久化 | `false` | 从根配置读取全部主机，只向受管配置文件写入变更 |
| `--managed-sshconfig` | 全局持久化 | `~/.ssh/config.local` | 受管写入文件路径（指定该参数会自动开启 managed mode） |
| `--ssh-config-readonly` | 全局持久化 | `LAZYSSH_SSH_CONFIG_READONLY` | 禁止修改配置与标签；只读查询、连接、SFTP、SCP、端口转发、Ping 与置顶仍可用 |
| `--json` | 全局持久化 *(仅子命令)* | `false` | 向 stdout 输出紧凑单行 JSON（TUI / `-c` 根命令路径会报错拒绝） |
| `-v, --version` | 根命令 | — | 打印版本号与 commit 哈希 |

---

## Headless CLI（脚本与 AI Agent）

`lazyssh` 提供 10 个规范单名（不设 `ls`、`rm` 等短命令别名）的非交互子命令，便于 Shell 脚本与本地 AI 编程 Agent（Claude Code、Codex、Cursor、Antigravity 等）安全发现和修改 OpenSSH 配置。

### 与 `lazyssh [filter]` 的向后兼容与消歧

- 原有 TUI 启动方式完全保留：`lazyssh prod` 依然以 `prod` 作为初始过滤词打开 TUI。
- 当过滤词恰好与子命令同名（`list`、`show`、`ping`、`sessions`、`import`、`add`、`edit`、`remove`、`tag`、`pin`）时，请使用 `lazyssh -f list` 或 `lazyssh -- list`。
- 直连与子命令同名的主机别名仍使用 `lazyssh -c list`。

### 子命令一览

#### 只读发现

| 子命令 | 参数与行为 |
|---|---|
| `list [query]` | 可选模糊 `[query]`；支持 `--tag <t>`（可重复或逗号分隔，大小写不敏感 AND 过滤）、`--writable-only`、`--pinned`。 |
| `show <alias>` | 精确别名查找（支持主别名或次要别名）。默认展示继承后的 `effective` 视图；加 `--declared` 仅展示该主机块自身的显式指令。 |
| `ping <alias>` | 通过 `ssh -G -F <config>` 解析真实目标并发起 TCP 探测。可达返回退出码 `0`，不可达或错误返回 `1`；开启 `--json` 时，已存在但不可达的主机仍会向 stdout 输出合法 JSON（`"reachable":false`）。 |
| `sessions` | 列出本机活跃的 SSH 客户端会话；可通过 `--alias <alias>` 精确过滤。 |

#### 安全写入

所有配置写入子命令均完整继承 `--ssh-config-readonly` / `LAZYSSH_SSH_CONFIG_READONLY`、`--managed-mode` Include 防护、多块拆分保护、`Match` 边界保留、通配符前置插入、原子 `0600` 软链安全写以及 `~/.lazyssh/backups/` 隔离备份。

| 子命令 | 参数与行为 |
|---|---|
| `import [command]` | 解析单参数 SSH 命令 / `ssh://` URI，或通过 `--stdin` / `-` 从标准输入读取（纯本地词法解析，绝不执行 shell）；支持 `--alias <name>`、`--tag <t>`（可重复或逗号分隔）、`--dry-run`。 |
| `add <alias>` | 支持 `--host`、`--user`、`--port`、`--identity`（可重复）、`--proxy-jump`、`--proxy-command`、`--local-forward` / `--remote-forward` / `--dynamic-forward`（可重复）、`--tag`（可重复或逗号分隔）、`-o, --option Key=Value`（可重复，覆盖全部受支持 OpenSSH 指令）以及 `--dry-run`。 |
| `edit <alias>` | 仅修改显式传入的主机局部指令（绝不烘焙 `Host *` 默认值；多别名块必须传主别名）。支持 `--rename <new>`、与 `add` 相同的连接/转发具名参数、`-o, --option Key=Value`、`--unset <Key>`（可重复）与 `--dry-run`。 |
| `remove <alias>` | 删除可写主机块（必须传主别名；多别名同块需传 `--yes` 确认），支持 `--dry-run`。 |
| `tag <alias>` | 不传写入 flag 时查看当前标签；支持 `--add` / `--remove`（可重复或逗号分隔）或 `--set` / `--clear`（与 `--add`/`--remove` 互斥）。仅写 `~/.lazyssh/metadata.json`，不触碰 SSH 配置。 |
| `pin <alias>` | 置顶主机（传 `--unpin` 取消置顶）。仅写 `~/.lazyssh/metadata.json`，只读模式下仍可用。 |

### 典型用法示例

```bash
# 1. 只读发现 + 紧凑 JSON 输出
lazyssh list prod --tag production --pinned --json
lazyssh show api-prod-01 --json
lazyssh show api-prod-01 --declared --json
lazyssh ping api-prod-01 --json
lazyssh sessions --alias api-prod-01 --json

# 2. 结合 --managed-mode 与 --dry-run 预检导入，不破坏 dotfiles
echo 'ssh -i ~/.ssh/id_ed25519 -p 2222 deploy@10.0.1.20' | \
  lazyssh --managed-mode import --stdin --alias staging-api --tag staging --dry-run --json

# 3. 确认无误后正式写入受管配置
echo 'ssh -i ~/.ssh/id_ed25519 -p 2222 deploy@10.0.1.20' | \
  lazyssh --managed-mode import --stdin --alias staging-api --tag staging --json

# 4. 新增主机并预览局部修改（-o 可设置任意 OpenSSH 指令，--unset 清除指定项）
lazyssh --managed-mode add worker-01 \
  --host 10.0.1.30 --user ubuntu --proxy-jump bastion \
  -o ServerAliveInterval=60 --tag worker --json

lazyssh --managed-mode edit worker-01 \
  --port 2222 --unset ProxyJump --dry-run --json

# 5. 仅修改 metadata.json 中的标签与置顶，不改动 SSH 配置（pin 不依赖 --managed-mode）
lazyssh --managed-mode tag worker-01 --add eu,batch --json
lazyssh pin worker-01 --json

# 6. 获取别名后直接交给原生 OpenSSH 连接或执行远端命令
ssh -F ~/.ssh/config -- worker-01
```

### 流规范、退出码与安全边界

- **严格的流分离**：`--json` 模式下向 `stdout` 输出单行紧凑 JSON（空数组统一序列化为 `[]`，省略零值时间），成功时 `stderr` 为空；失败时 `stdout` 严格保持为空，错误信息写入 `stderr`（唯一例外是 `ping` 探测已存在但不可达的主机：此时仍向 `stdout` 输出 `"reachable":false` 的合法 JSON、`stderr` 为空并返回退出码 `1`）。非 JSON 模式输出无 ANSI 颜色与 emoji 的纯文本表格或 `Key: Value`。
- **只读沙箱友好**：若 `$HOME` 不可写，headless 子命令会自动降级为空日志实现，只读查询仍可正常执行。
- **职责与安全边界**：`lazyssh` 仅负责 OpenSSH 配置与主机目录管理，不存储任何凭证，也不包装远程命令执行；定位或更新主机后，连接与文件传输均直接交给原生 `ssh -F <config> -- <alias>` / `scp`。
- **开箱即用的 Agent Skill 模板**：可直接将 [docs/agent-skill.md](docs/agent-skill.md) 复制为本地 Agent 的 `SKILL.md`（例如 `~/.agents/skills/lazyssh/SKILL.md` 或 `~/.claude/skills/lazyssh/SKILL.md`）。

---

## Managed 模式（Dotfiles 工作流）

如果 `~/.ssh/config` 纳入了 Git dotfiles 仓库，可在共享默认块之前引入一个本地受管文件：

```sshconfig
# ~/.ssh/config（由 dotfiles 仓库管理）
Include ~/.orbstack/ssh/config
Include ~/.ssh/config.d/*.conf
Include ~/.ssh/config.local

Host *
    ServerAliveInterval 60
    TCPKeepAlive yes
```

> [!TIP]
> 请将 `Include ~/.ssh/config.local` 放在需要覆盖的 `Host *` 默认块**之前**，且**不要**放在具体 `Host <名称>` 块内部（OpenSSH 会将 `Host` 块内的 `Include` 视为仅对该主机生效的条件引入）。

```bash
lazyssh \
  --sshconfig ~/.ssh/config \
  --managed-mode \
  --managed-sshconfig ~/.ssh/config.local
```

- **Include 防护**：受管文件（如 `~/.ssh/config.local`）必须已被根配置 `Include`（直接路径或匹配通配符），否则新增主机时会拒绝写入并给出明确指引，避免产生“写进去却搜不到”的黑洞主机。
- **首次匹配所有权**：仅首次定义位于 `~/.ssh/config.local` 的单块主机可编辑（`🏠`）；根配置、其他引入文件以及跨多块拆分的主机均保持只读（`🔗`）。
- **写入隔离、连接一致**：所有增删改只修改 `~/.ssh/config.local`，而发起连接始终使用 `-F ~/.ssh/config`，与原生 `ssh` 行为完全一致。

---

## 命令导入、SCP 与 SFTP 说明

- **剪贴板 / CLI 导入 SSH 命令（`v` / `lazyssh import`）**：纯本地词法解析，绝不执行命令或 shell 展开。支持常用参数（`-p`、`-i`、`-J`、`-L/-R/-D`、`-l`、`-b`、`-B`、`-e`、`-c`、`-m`、`-S`、`-M`、`-g`、`-A/-a`、`-X/-x/-Y`、`-C`、`-4/-6`、`-T/-t`、`-N`、`-s`、`-q/-v`、`-o Key=Value`）及 `ssh://` URI；拒绝不支持参数（含独立 `-F`）、shell 运算符（`;`、`|`、`&`、`<`、`>`、`` ` ``）与 URI 密码。位置参数形式的远端命令自动转义字面量 `%`，`-o RemoteCommand=...` 原样保留 OpenSSH 模板占位符。
- **SCP 命令生成器（`P`）**：生成可复制的 `scp -F <config> [-r] -- <src> <dst>` 命令，不会自动发起传输。可选 `Legacy SCP (-O)` 自动转义远端空格与 shell 元字符，同时保留开头 `~`/`~/` 交由远端展开；本地 `~` 在本机展开（保留末尾斜杠）；Windows 下遇到 `$` 或 `` ` `` 会在预览区提示 PowerShell 转义注意事项。
- **系统 SFTP（`F`）**：直接运行 `sftp -F <config> -- <alias>`，退出后返回 lazyssh。`P` 与 `F` 在只读模式下均可用。

---

## 快捷键速查

### 主界面

| 分类 | 按键 | 说明 |
|---|---|---|
| **导航与焦点** | `0` / `/` | 打开并聚焦搜索栏 |
| | `Enter` *(搜索栏内)* | 保留筛选并将焦点切回主机列表（搜索词为空时收起） |
| | `Esc` *(搜索栏内 / 筛选可见时)* | 清空筛选并收起搜索栏 |
| | `↓` / `↑` *(搜索栏内)* | 聚焦主机列表（`↓` 直落第 0 项最佳匹配；`↑` 回绕至末项） |
| | `1` / `2` | 聚焦主机列表 / 聚焦详情面板 |
| | `↑` `↓` / `j` `k` | 列表上下移动，或详情面板聚焦时上下滚动 |
| | `Enter` / `q` | SSH 连接选中主机 / 退出 |
| **主机管理** | `a` / `e` / `d` | 新增 / 编辑 *(仅可写主机)* / 删除主机 |
| | `C` / `v` | 克隆选中主机 / 从剪贴板导入 SSH 命令 |
| | `t` / `p` | 编辑标签 *(仅改元数据)* / 置顶或取消置顶 |
| **工具与传输** | `c` / `h` | 复制完整 `ssh` 命令 / 复制主机地址 |
| | `F` / `P` | 启动系统 `sftp` / 打开 SCP 命令生成器 |
| | `f` / `x` | 打开端口转发向导 / 停止后台转发 |
| | `g` / `r` | TCP Ping 检测 / 刷新列表与活跃会话 |
| **视图偏好** | `s` / `S` / `T` | 切换排序（`Alias` ↔ `Last SSH`）/ 反转排序 / 切换深浅主题 |

### 主机编辑表单内

| 按键 | 说明 |
|---|---|
| `Ctrl+←` / `Ctrl+→` | 上一页 / 下一页标签（表单内任意位置可用） |
| `Ctrl+H` / `Ctrl+L` | 上一页 / 下一页标签（在文本输入框中 `Ctrl+H` 保留为退格删除） |
| `Ctrl+S` / `Esc` | 保存主机配置 / 取消并返回主界面 |

---

## 安全说明

- **不存储凭证**：不读取、不保存、也不传输任何私钥、密码或通行短语。
- **直接调用系统 OpenSSH**：SSH、SFTP 与端口转发均直接委托本机 `ssh` / `sftp`，原生兼容 `ssh-agent`、1Password SSH Agent 与硬件安全密钥。
- **严格文件权限**：配置文件采用 `0600` 原子替换，备份集中隔离于 `0700` 权限的 `~/.lazyssh/backups/`。
- **漏洞反馈**：如发现安全问题，请按 [SECURITY.md](SECURITY.md) 指引通过私密渠道报告。

---

## 参与贡献

```bash
git clone https://github.com/urzeye/lazyssh.git
cd lazyssh

make test
make lint
```

PR 标题需符合 Conventional Commits 规范（`fix`、`feat`、`improve`、`refactor`、`revert`、`test`、`ci`、`docs`、`chore`；scope 可选，如 `ui`、`cli`、`config`、`parser`、`release`）。

---

## 协议与致谢

本项目基于 [Apache License 2.0](LICENSE) 开源。

- [Adembc](https://github.com/Adembc) — 原项目 [`lazyssh`](https://github.com/Adembc/lazyssh) 作者
- [rivo/tview](https://github.com/rivo/tview) & [gdamore/tcell](https://github.com/gdamore/tcell) — 终端 UI 框架
- [derailed/k9s](https://github.com/derailed/k9s) & [jesseduffield/lazydocker](https://github.com/jesseduffield/lazydocker) — 工作流灵感来源
