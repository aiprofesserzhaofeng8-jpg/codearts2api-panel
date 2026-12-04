# 在隔离的 Codex 中测试面板模型

安装 Codex CLI 和 Python 3 后，在仓库根目录运行。默认连接本机面板 `http://127.0.0.1:10087`。

```bash
python3 scripts/codex-lab.py
```

输入面板 API Key（隐藏输入、不落盘），进入后输入 `/model`。用方向键选模型，
回车后选思考等级；Max 位于 `More reasoning…` 中。使用菜单提示的 `s session`
可只对当前会话生效，默认选择会保存在测试环境中。

首次启动优先选择目录中的 kimi-k3。之后保留用户的菜单选择。
也可以输入 `/model workbuddy/cn/glm-5.4` 直接切换当前会话。

可让模型创建小程序、修改文件、运行测试、搜索资料。测试文件夹：

```text
~/.local/share/codex-codearts-lab/workspace
```

恢复测试会话：

```bash
python3 scripts/codex-lab.py resume
```

启动时按当前密钥检查目录。Codex 通过 `model_catalog_url` 拉取分组可见模型，并自行缓存刷新结果。只有有完整
客户端参数的模型进入菜单；未加入的模型见
`~/.local/share/codex-codearts-lab/catalog-report.json`。目录不保证每个模型当前
都有可用账号；调用错误仍由网关如实返回。

模型切换使用各模型自己的上下文与图片能力。思考档位复用面板的 Responses
能力，未声明档位的模型不编造档位。测试环境把自动压缩阈值设为最多 45000，
小窗口模型使用窗口的 70%，避免当前 Kimi 服务端 1024 阈值导致频繁压缩。

## 原来的 Codex 保持原样

- `codex`：原来的配置、登录与历史。
- `codex-codearts`：独立的只读工作区入口。
- `codex-codearts-lab`：新的模型菜单测试环境，状态保存在独立 `home` 目录。

测试入口不复制会员登录、不修改 `~/.codex`，密钥只放在本次进程环境。
会员订阅与此入口配置无关；请求走面板，使用其上游账号及额度。

默认使用 workspace-write 沙箱、禁止提权、工具网络关闭；可以在测试工作区
写文件。内置搜索由客户端经网关执行。不要通过 `/permissions` 放开权限，
也不要用命令行把工作目录改到正在使用的项目。此环境提供配置/会话隔离和
写入沙箱，不是隐藏宿主文件的虚拟机。

## 维护

实现为 [codex-lab.py](../scripts/codex-lab.py)，本机命令是调用它的小型启动器。
刷新目录并检查沙箱、但不调用模型：`python3 scripts/codex-lab.py --check`。
每次启动保留 Codex 菜单写入的测试环境偏好。

需要文件模式时，运行 `python3 scripts/codex-lab.py --codex-catalog file`。旧版面板或超过 1 MiB 的目录也使用文件模式。详见
[网关目录格式](https://learn.chatgpt.com/docs/enterprise/roll-out-a-gateway)。
