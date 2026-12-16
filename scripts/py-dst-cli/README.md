# py-dst-cli

辅助 Python 工具集，用于解析 DST 配置/世界设置、查询 Steam Workshop 模组信息、查询服务器版本以及提取部分游戏资源。

> **模组隐藏铁律提醒**：本工具可以读取/解析 `modinfo.lua`，但“隐藏模组”必须遵守 [docs/mod-hiding.md](../../docs/mod-hiding.md)：只改 `client_only_mod = true`、`server_only_mod = false`、`server_filter_tags = {}`，**不要**从 `modoverrides.lua` 删除模组；客户端必需模组（`all_clients_require_mod = true`）不得隐藏；必须覆盖本地 `mods/`、`ugc_mods/` 与工坊缓存，并在每次启动世界前重新应用（面板 `internal/service/modhide` 已自动化）。不要把 Steam API Key 或 cluster token 提交到仓库。

## 目录

```text
py-dst-cli/
├── main.py                          # 主入口
├── dst_version.py                   # DST 服务器版本查询
├── parse_world_setting.py           # leveldataoverride.lua / 世界配置解析
├── parse_mod.py                     # Steam Workshop 模组信息解析
├── parse_TooManyItemPlus_items.py   # TooManyItemPlus 物品数据解析
├── parse_world_webp.py              # worldgen_customization.tex 资源处理
├── dst_world_setting.json           # 世界配置数据
├── requirements.txt
└── steamapikey.txt                  # 本地 Steam Web API Key（不要提交真实值）
```

## 安装

```bash
python3 -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
```

在 `steamapikey.txt` 写入自己的 Steam Web API Key（https://steamcommunity.com/dev/apikey），或将文件加入 `.gitignore` / 仅本地保存。

## 使用

```bash
python main.py                       # 交互主入口
python dst_version.py                # 查询 DST 版本（输出 JSON）
python parse_world_setting.py        # 生成 dst_world_setting.json
python parse_mod.py <workshop_id>    # 查询工坊模组信息
python parse_TooManyItemPlus_items.py
python parse_world_webp.py
```

- 解析/修改模组时不要破坏 `modinfo.lua` 的隐藏字段；更新模组后由面板在下次启动世界前自动重新隐藏。
- 查询游戏版本或模组信息需要外网访问 Steam；下载游戏本体可用面板更新接口或 SteamCMD `app_update 343050`。
- 游戏资源可从本地 DST 安装目录的 `data/images/` 获取，或使用 SteamCMD/DepotDownloader 下载（`-app 343050`）。
- 修改配置/存档前先停止世界并备份 `/app/data`。

## 相关文档

- 32 位 Linux LuaJIT 部署：[docs/32bit-luajit.md](../../docs/32bit-luajit.md)
- 模组隐藏铁律：[docs/mod-hiding.md](../../docs/mod-hiding.md)
