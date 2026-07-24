# TGF 项目约束

本文件适用于本仓库全部目录。修改框架、`tgfctl`、示例、文档或发布元数据时，除完成对应代码与测试外，
还必须执行下面的 `tgf-server-dev` 联动判断。

## `tgf-server-dev` 联动约束

`tgf-server-dev` 是与本项目绑定的项目级 Skill。仓库内
`.claude/skills/tgf-server-dev/` 是其权威源；`tgfctl` 的内嵌脚手架是生成模板的唯一权威源，
Skill 不得复制或维护另一套模板。

每次变更在验收前都必须根据最终差异判断是否影响 Skill。判断依据是外部使用合同和生成项目行为，
不能只看修改的文件路径。

以下变化必须同步 Skill：

- 公开 Go API、名称、签名、弃用方式或推荐调用方式变化；
- 启停、服务发现、配置、RPC、网关、安全、错误处理或数据一致性的默认行为和约束变化；
- `tgfctl` 命令、参数、版本规则、校验逻辑、profile、内嵌模板或部署产物变化；
- 支持场景、官方示例或生成项目应遵循的目录与编码规范变化；
- Go 版本、公开模块版本、依赖来源或发布基线变化，导致 Skill 的工具链或版本说明失真。

以下变化通常不需要同步 Skill，但仍必须记录判断依据：

- 不改变公开行为、配置或使用方式的内部重构；
- 只增强既有行为覆盖的测试；
- 不影响操作步骤、API 含义或示例正确性的文字、注释和格式修正；
- 不改变调用合同的内部性能优化。

若判断为需要同步：

1. 先完成框架、示例和 `tgfctl` 的实现与影响范围测试，再修改仓库内 Skill 权威源。
2. 只更新受影响的 `SKILL.md`、`references/`、`scripts/` 或 `agents/openai.yaml`；不要做无关重写。
3. 若本机存在 `$CODEX_HOME/skills/tgf-server-dev/tgf-server-dev/`，在仓库源通过验证后由仓库源同步到安装副本，
   不得反向覆盖仓库源，并验证八个受管文件规范化后一致。
4. 运行 Skill 声明的 `quick_validate.py`、`t-sys-skill/lint_skill.py`、
   `scripts/check_skill_contract.py` 和 `scripts/forward_test_generator.py`；生成项目必须继续依赖公开
   `github.com/thkhxm/tgf/v2` 模块，不得用本地 `replace` 冒充公开消费者。
5. 在任务、PR 或发布证据中记录 `updated`、修改文件、验证命令和结果。

若判断为不需要同步，在任务或 PR 中记录 `not_required` 及具体理由；不要为了制造“已同步”的表象修改 Skill。

未发布代码可以用明确的本地 checkout 测试 `tgfctl`，但不得把未发布版本写成公开可用基线。
只有正式 tag 能通过公开模块解析后，才能更新 Skill 的公开版本基线并完成公开 consumer 前向验证。
项目自己的 `go.work` 始终允许存在，不得把全局 `GOWORK=off` 当作 Skill 或生成项目的固定规则。
