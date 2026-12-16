# 模组隐藏铁律（纯净无 Mod 服务器）

> 适用于本仓库的 32 位 Linux LuaJIT 面板分支。目标：服务器功能模组照常运行，但服务器模组列表对玩家保持“纯净无 mod”。

## 铁律

1. **隐藏 ≠ 卸载，禁止从 `modoverrides.lua` 删除模组。**
   DST 专用服务器是否加载模组由 `modoverrides.lua`（以及 `dedicated_server_mods_setup.lua` / `modsettings.lua` / 模组内置强启）决定；把模组从 `modoverrides.lua` 删掉会让功能一起消失。
2. **隐藏只改 `modinfo.lua` 的三个字段：**

   ```lua
   client_only_mod    = true
   server_only_mod    = false
   server_filter_tags = {}
   ```

   DST 的 `KnownModIndex:GetServerModNames()` 只返回 `client_only_mod` 不为 true 的模组，而 `ModWrangler:LoadMods()` 仍会按 `modoverrides.lua` 加载这些模组，因此服务器端逻辑（`modmain.lua`、组件、命令、定时任务）继续生效。
3. **只能隐藏客户端不需要下载的模组。**
   如果模组的 `all_clients_require_mod = true`，必须跳过、保持可见，否则客户端不会同步/加载必需模组，会造成联机异常。`all_clients_require_mod = false`（或未设置）的服务器功能模组才可隐藏。
4. **必须覆盖所有副本，不能只改一个文件。**
   至少覆盖：
   - `<game>/mods/*/modinfo.lua`（本地 mod）
   - `<game>/ugc_mods/<cluster>/<shard>/content/322330/*/modinfo.lua`（每个分片的 UGC 副本）
   - `<mod_download_path>/steamapps/workshop/content/322330/*/modinfo.lua`（工坊下载缓存）

   只改其中一个，重启或换分片后仍可能露出马脚。
5. **必须每次启动世界前重新应用。**
   Steam Workshop 更新、面板重新下载/更新模组、容器重建或重新安装模组，都可能把 `modinfo.lua` 覆盖回默认值。手动改一次不算修好；必须自动化并幂等重复执行。
6. **启动后必须验证两件事：**
   - 服务器模组列表为空：`KnownModIndex:GetServerModNames()` 返回 0 个模组；
   - 功能模组仍被加载：日志有 `Loading mod: ...`，且模组功能函数/命令存在（如地面清理 Pro 的 `gc_clean` 是 `function`）。
7. **LuaJIT 是特殊模组，不能按普通模组卸载。**
   `DontStarveLuaJit2` 的 `modinfo.lua` 保持隐藏字段，`modmain.lua` 通过 `force_enable_mod.lua` / 转换模组强制以虚拟服务器模组加载；游戏更新后还要重新执行 `install-luajit.sh --repair --hide --selftest --no-set-bin`（或 `Mod/install_linux.sh`），避免启动器和 UGC 副本被覆盖。

## 本面板的自动化实现（修好后的用法）

面板已把上述铁律固化到后端 `internal/service/modhide`，并在**模组页右上角**提供三选一模式开关：

- **设置位置与 API**：模组页 →「模组隐藏」分段选择（`hide_mods` 字段，`GET/POST /api/dst/config`）；同步写入 `dst_config`。旧配置缺少此项或为布尔 `true` 时默认 `auto`（自动检测），旧布尔 `false` 视为 `off`（不隐藏）。
  - `hide`（**隐藏**）：强制隐藏所有 `modinfo.lua`，包括 `all_clients_require_mod = true` 的模组。可能让客户端缺少必需模组，除非明确不需要客户端同步，否则不推荐；UI 与文档均会提示风险。
  - `off`（**不隐藏**）：把现有 `modinfo.lua` 的隐藏字段恢复为可见（`client_only_mod = false`、`server_only_mod = false`、`server_filter_tags = {}`），让模组正常出现在服务器列表；不会删除 `modoverrides.lua` 条目。
  - `auto`（**自动检测**，推荐/默认）：只隐藏客户端不需要的模组，遇到 `all_clients_require_mod = true` 自动跳过，严格遵守上面的铁律。
  - 切换模式后保存 `dst_config` 会立即按新模式扫描并执行（隐藏/取消隐藏），无需重启世界。

- **触发时机**：
  - `LinuxProcess.Start()` 与 `StartAll()`：在 `repair.Ensure()`、`ensureLuaJIT()` 之后、真正启动 `screen` 之前；
  - 面板保存模组配置（`LevelService.UpdateLevels` / `UpdateLevel`）之后立即执行，不需要重启世界；
  - 面板下载/更新/添加模组（`ModHandler.GetModInfo` / `UpdateMod` / `UpdateAllModInfos` / `AddModInfoFile`）之后立即执行；
  - 保存 `dst_config`（包括在模组页切换“模组隐藏”三选一模式）后立即按当前模式执行（`auto`/`hide` 隐藏，`off` 恢复可见）。
- **扫描范围**：本地 `mods/`、当前集群所有分片的 `ugc_mods/`、`mod_download_path` 下的工坊缓存；路径去重、幂等写入。
- **跳过规则**：`auto`（自动检测）模式下 `all_clients_require_mod = true` 的模组自动跳过并记录日志，不破坏需要客户端同步的模组；`hide`（强制隐藏）模式会连它们一起隐藏，请确认不需要客户端同步；`off`（不隐藏）模式则恢复可见。
- **保留原格式**：只替换有效的赋值行，保留注释、行尾与 CRLF；缺失字段按 `all_clients_require_mod` / `api_version` / `dst_compatible` 后插入。
- **无需手动操作**：启动世界、页面保存模组设置/更新模组时自动按当前模式执行；无需再执行 `sed`、也无需依赖 `/root/dsluajit-oneclick.sh`。需要临时显示模组时在模组页选择“不隐藏”，面板会恢复可见字段；选择“自动检测”或“隐藏”后立即重新隐藏。

> 如果手动安装或换用其它启动方式（不经过本面板），仍需在启动前对上述所有 `modinfo.lua` 副本应用同一组字段。

## 验证方法

启动 Master/Caves 后查看服务器日志：

```text
Loading mod: workshop-3757274642 (地面清理Pro) Version:1.0.0
Loading mod: workshop-3444078585 (DontStarveLuaJit2) Version:3.6.1
[luajit] current vm type:  jit  target vm type:  jit
```

向两个分片的 screen 控制台发送（`screen -S DST_8level_Master_<cluster> -p 0 -X stuff '...\n'`）：

```lua
local t=KnownModIndex:GetServerModNames()
local n=0
for _ in pairs(t) do n=n+1 end
print("MODTEST mods="..n.." list="..table.concat(t,",").." gc="..type(gc_clean))
```

预期两个分片都输出：

```text
MODTEST mods=0 list= gc=function
```

- `mods=0 list=` 表示服务器模组列表已纯净，LuaJIT 和地面清理 Pro 都没有露出。
- `gc=function` 表示地面清理 Pro 的 `modmain.lua` 仍在服务端加载运行。
- `[luajit] current vm type: jit` 表示 LuaJIT 注入仍然生效。

## 常见问题

| 现象 | 原因与处理 |
|---|---|
| 更新/重设模组后又出现在服务器模组列表 | `modinfo.lua` 被覆盖，或模式被设为“不隐藏”；在模组页选择“自动检测”/“隐藏”即可立即恢复隐藏，或重启世界触发；确认日志 `已自动隐藏模组: ...` |
| 隐藏后模组功能失效 | 检查是否误删了 `modoverrides.lua` 条目；隐藏只需要改 `modinfo.lua`，不要改启用状态 |
| 联机时客户端报缺少模组 | 该模组设置了 `all_clients_require_mod = true`；自动检测模式会跳过它。若手动用了“隐藏”强制模式，请切回“自动检测”或“不隐藏” |
| LuaJIT 启动器/注入失效 | 游戏更新覆盖了 ELF/启动器或 UGC 副本；执行 `bash /app/install-luajit.sh --repair --hide --selftest --no-set-bin` 后重启世界 |
| 控制台 `jit` 为 nil | LuaJIT 的 `luajit_surface.lua` 会有意隐藏 `jit`/`ffi`，以启动日志 `current vm type: jit` 为准 |

## 新装模组检查清单

- [ ] 确认 `all_clients_require_mod` 不为 `true`
- [ ] 在面板正常启用/配置该模组（保留 `modoverrides.lua` 条目）
- [ ] 确认模组页右上角“模组隐藏”为“自动检测”（或按需选择“隐藏”/“不隐藏”）并重新启动世界
- [ ] 确认日志仍有 `Loading mod: ...`
- [ ] 控制台确认 `KnownModIndex:GetServerModNames()` 不含该模组，且模组功能正常
