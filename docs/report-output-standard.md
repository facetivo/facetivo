# 看板报表输出规范与输入约定

## 1. 使用范围与配置入口

本功能把 `references/html规范.md` 的展示规则应用到看板与聊天 chart fence：表格、透视表、数字卡、图表轴、数值标签和 tooltip 共用指标格式。不是只换 CSS。

- 所有看板面板（包括现有面板）默认使用这套表格、数字卡与图表样式，没有“报表面板/普通面板”之分，也没有样式开关。
- 面板编辑器的“输出格式与标注” JSON 仅声明查询返回值的单位、目标、异常等展示规则；不填写也不影响规范样式。
- JSON 不合法时显示错误并阻止保存。
- 输出规则保存为可选的 `panel.report`，SQL 与 dataset 模式都支持；不修改或补写 SQL、question、Measure、拖拽、默认聚合、图种选择和表单回读。所有这些逻辑保持最新 main。原有 `format` 仍可配置；显式逐指标输出规则优先，不重复缩放百分比。
- chart fence 同样默认使用规范样式，且支持可选的 `report`。fence 图种字段是 `viz.type`，内部存储的面板则是 `viz.kind`。
- 原有字段/指标显示名逻辑不变；业务配置始终引用查询列 key，而不是中文或英文显示名。

## 2. 必须明确的输入

所有输入是查询返回列的 key，数据库字段可以用 SQL alias 映射。不能把没有返回的数据当成零，也不能靠字段名字猜单位或成熟度。

| 能力 | 需要的输入 / 配置 |
|---|---|
| 金额、安装数、CPI、百分比 | 原始数值；`metrics[key].kind`；比率注明 `scale` |
| 用分子分母计算指标 | `numerator` 与 `denominator` 两列 |
| 已算好的比率防止零分母 | `source` 数值列 + `denominator` 防护列 |
| 相对环比 | `current`、`baseline`，表示本期和基期的同口径数值 |
| 百分点差 | 本期/基期比例；`kind: pp`；`scale` 说明输入是比例还是百分数 |
| 新增 / 低基数 | 基期美元消耗 `baselineSpend`，以及异常规则开关/阈值 |
| D7 是否成熟 | 已过天数、统计日期或成熟布尔值，三者之一 |
| D7 环比是否可以算 | 本期 `maturity` 与基期 `baselineMaturity`，都达到要求才计算 |
| 目标 / 对标线 | 明确的参考值、对应系列与参考线类别 |
| 产品命名 | 产品 ID 和全名，或为宽表系列配置 `panel.labels` |
| 区域固定顺序与颜色 | 查询先将区域归一为“欧美、东南亚、拉美、中东、其他” |
| 合计 | 全量明细与聚合方式，或查询返回的合计行及识别字段 |
| ROAS 目标达成 | 实际 ROAS 与目标 ROAS，两者都配置成规范化百分数 |

金额原始输入必须是美元，不是美分、人民币或已经缩写的 `$12k`。不支持在渲染层虚构汇率或自动换汇。

## 3. 配置结构

不需要添加 `report` 才能使用规范样式。需要业务指标计算时，`report` 包含 `preset` 和 `metrics`；`generic` 可以为空配置，其他预设至少配置一个指标。

| 属性 | 含义 |
|---|---|
| `preset` | `generic / dailySpend / roas / regions / ctrCvr / products / productRoas / retention / attainment` |
| `metrics` | 输出 key → 指标定义。计算指标可以是查询没有直接返回的虚拟 key |
| `columns` | 表格可见列及顺序；可以隐藏分子、分母、基期、成熟度等辅助输入 |
| `dimensions` | 声明名称/ID维度列。名称维度不加千分位，不把数字ID当成指标 |
| `height` | 图高，220–340px；不填使用预设高度 |
| `seriesOrder` | 图表输出系列的展示顺序；不改变编辑器选择的 measure 或 query；区域预设始终使用规范固定顺序 |
| `product` | `{idField, nameField}`；显示“ID (产品名)”，原始ID保留给筛选和下钻 |
| `totalRow` | `{field, value}` 识别查询已有合计行；例如 `{field: "name", value: "Total"}` |
| `totals` | 输出指标 → `sum / weighted`；与 `totalRow` 二选一 |
| `references` | `[{series, value, label, kind: "target" 或 "benchmark", color?}]` |
| `attainment` | `{actual, target}`，引用两个已配置的 ROAS 指标 |

辅助计算字段默认隐藏；`columns` 可以显式指定。额外可见数字列必须声明为指标或名称维度，不能默默使用错误单位。表格未配置成指标的首列默认作为名称列。

### 指标定义

| 属性 | 含义 |
|---|---|
| `kind` | `number / spend / install / dailyInstall / cpi / roas / ctr / cvr / retention / change / pp` |
| `source` | 返回值列，默认等于输出 key |
| `numerator / denominator` | 计算 `分子 ÷ 分母`；分母为0、缺失或非有限数时显示 `-` |
| `current / baseline` | 成对提供，只有 `change / pp` 使用；不能同时再配置分子计算 |
| `baselineSpend` | 基期美元消耗列；开启新增或低基数判断必须提供 |
| `scale` | `ratio` 表示0.1762→17.62%；`percent` 表示17.62→17.62% |
| `stage` | `D0 / D1 / D3 / D7`，显式驱动阶段颜色及标签位置 |
| `decimals` | 通用数字0–6；金额/安装/环比固定0、CPI固定2、pp固定1、比率允许1或2 |
| `direction` | `CL`：增加为好；`CLi`：减少为好。变化默认CL，CPI变化明确设CLi |
| `newWhenZero` | 基期消耗为0且本期为正时标“新增”，不显示增长百分比 |
| `lowBaseThreshold` | 基期消耗低于该美元阈值标“低基数”，不计算巨大百分比 |
| `maturity / baselineMaturity` | 成熟度规则，分别作用本期与基期 |
| `axis` | `left / right`；不同量纲禁止共用同一轴，最多两轴 |
| `color / labelPosition` | 明确的系列颜色 `#RRGGBB`、标签 `top / bottom`；不填用规范默认 |

比率只在计算层归一化一次。表格、轴和 tooltip 读取归一化数值，不重复乘100。

### 数字与语言

| 类型 | 输出示例 |
|---|---|
| 消耗 | `$47,130` |
| Install / 日均Install | `154,495` / `22,071` |
| CPI | `$1.18`、`$1.00` |
| ROAS / CTR / CVR / 留存 | `17.62%`、`68.6%` |
| 相对环比 | `+5%`、`-27%`；零为 `0%` |
| 百分点变化 | `+2.5pp`、`-2.5pp` |
| 缺失/非法数值 | `-`，不输出空白、NaN、undefined或无穷大 |

美元符号、小数点、逗号千分位不随界面语言改变。界面语言只影响名称和徽章。图表消耗柱顶按规范省略 `$`；轴/tooltip保留美元单位；其他位置不使用k/M缩写。

### 成熟度与异常判定

成熟度示例：`{"days":7,"ageField":"age_days"}`。必须且只能选择一个输入：

- `ageField`：已经过的天数，≥days为成熟。
- `dateField`：统计/cohort日期；`asOf` 可固定报表时点，例如 `2026-11-09T00:00:00Z`。静态历史报告必须明确asOf，避免重新打开时成熟度随当前时间变化。
- `matureField`：布尔值，支持true/false或1/0，含相应字符串。

判定顺序：缺失必要成熟度输入 → `-`；未成熟的变化 → “未满N天”；新增 → “新增”；低基数 → “低基数”；零分母/非法值 → `-`；否则计算。

D7原值可以保留，但加“未满7天”徽章。折线未成熟部分绘制虚线并加`*`。未成熟本期或基期不参与环比。没有配置成熟度规则意味着输入方确认该系列可以作为普通值展示，不代表系统已经验证D7成熟。

## 4. 完整示例

以下SQL仅展示需要返回的列。替换成真实可访问表和字段；不要把示例表名直接当生产数据源。

### 金额、Install、CPI同表

```json
{
  "sql": "select day, spend, installs from campaign_daily",
  "report": {
    "preset": "generic", "columns": ["day", "spend", "installs", "cpi"],
    "metrics": {
      "spend": {"kind": "spend"},
      "installs": {"kind": "install"},
      "cpi": {"kind": "cpi", "numerator": "spend", "denominator": "installs"}
    }
  }
}
```

### CTR/CVR双轴

```json
{
  "sql": "select day, clicks, impressions, conversions from campaign_daily",
  "viz": {"type": "line", "x": "day", "series": [{"key": "ctr", "type": "line"}, {"key": "cvr", "type": "line"}]},
  "report": {"preset": "ctrCvr", "metrics": {
    "ctr": {"kind": "ctr", "numerator": "clicks", "denominator": "impressions", "scale": "ratio"},
    "cvr": {"kind": "cvr", "numerator": "conversions", "denominator": "clicks", "scale": "ratio"}
  }}
}
```

### 消耗环比：新增与低基数可配置

```json
{
  "sql": "select name, current_spend, baseline_spend from weekly_comparison",
  "report": {"preset": "generic", "columns": ["name", "spend_change"], "metrics": {
    "spend_change": {"kind": "change", "current": "current_spend", "baseline": "baseline_spend", "baselineSpend": "baseline_spend", "newWhenZero": true, "lowBaseThreshold": 100, "direction": "CL"}
  }}
}
```

基期0、本期有消耗→新增；0<基期<100→低基数；基期100、本期105→`+5%`。阈值按业务在配置里改，未提供基期数据则不能判断。

### 百分点差与D7成熟度

```json
{
  "sql": "select day, d7_ratio, previous_d7_ratio, age_days, previous_age_days from weekly_roas",
  "viz": {"type": "line", "x": "day", "y": "d7"},
  "report": {"preset": "roas", "metrics": {
    "d7": {"kind": "roas", "stage": "D7", "source": "d7_ratio", "scale": "ratio", "maturity": {"days": 7, "ageField": "age_days"}},
    "d7_change": {"kind": "pp", "current": "d7_ratio", "baseline": "previous_d7_ratio", "scale": "ratio", "maturity": {"days": 7, "ageField": "age_days"}, "baselineMaturity": {"days": 7, "ageField": "previous_age_days"}}
  }, "references": [{"series": "d7", "value": 20, "label": "D7目标", "kind": "target"}]}
}
```

`references.value:20`指展示后的20%，不是0.2。图表用D7橙色，未成熟末段虚线加星号；同一输入也可换成表格显示变化徽章。

### 实际ROAS / 目标成对条形

```json
{
  "sql": "select product, d7_ratio, target_percent, age_days from product_roas",
  "viz": {"type": "bar", "x": "product", "series": [{"key": "actual", "type": "bar"}, {"key": "target", "type": "bar"}]},
  "report": {"preset": "attainment", "metrics": {
    "actual": {"kind": "roas", "stage": "D7", "source": "d7_ratio", "scale": "ratio", "maturity": {"days": 7, "ageField": "age_days"}},
    "target": {"kind": "roas", "source": "target_percent", "scale": "percent"}
  }, "attainment": {"actual": "actual", "target": "target"}}
}
```

实际12%、目标15%→达成80%。实际或目标缺失/无效、目标≤0、实际未成熟时达成为`-`；不回退成未经校验的原始数字。上方显示一句话总结，下方实际蓝色/目标浅灰成对条形。

## 5. 各图规则

| 预设 | 输出规则 / 必需输入 |
|---|---|
| `generic` | 按指标统一单位、轴、标签、tooltip；指标量纲最多两种 |
| `dailySpend` | 日期+消耗，柱宽36%、圆角3、顶部整数；可配CPI右轴折线 |
| `roas` | D0浅蓝/D7橙色、平滑0.3、圆点7、线宽2.5；D0标签上/D7下；纵轴至少120且留峰值余量；目标红色虚线 |
| `regions` | 日期×区域+消耗；查询使用规定五区域；固定色序；柱宽40%；金额≥25且占比≥8%才显示段内金额(占比)；柱顶合计；高320px |
| `ctrCvr` | CTR蓝左轴、CVR绿右轴，顶端百分比标签，轴与tooltip都有% |
| `products` | 产品ID作为分组或宽表指标列；固定五色循环；顶部滚动图例，18字符截断、悬停显示完整名；高340px |
| `productRoas` | 产品ROAS折线，颜色与产品消耗图保持同顺序；顶部图例；高340px |
| `retention` | D1蓝/D3绿/D7橙，百分比轴固定0–100；可配D1/D7对标虚线；高300px |
| `attainment` | 产品+实际ROAS+目标ROAS；上方总结与成对横条；高220px |

所有规范图关闭动画，使用深蓝白字tooltip、顶部roundRect图例、11.5px轴文字、浅灰Y轴分割线。标签零值不显示，启用避让；图例和标签保留布局间距。

## 6. 查询粒度、合计与兼容性

- 日期趋势图需每个日期/系列只有一行。重复x或x+split组合明确报错；查询必须先聚合，不能静默取第一行。
- 分组图 `viz.split` 只绘一个指标。多指标请拆面板；透视表可以同时显示多个指标。
- 区域值必须在查询层归一化；不能按未知英文地区猜属于哪个区域。
- 规范堆叠使用绝对值，不接受原有percent stacking，避免金额被改成比例。
- 合计行在表格用蓝底加粗显示，所有图表绘图排除合计行，避免饼图等重复统计。
- `sum`只用于可加总数值；CPI、ROAS、CTR等使用`weighted`，按总分子÷总分母重新计算，禁止平均比例或直接求和。
- 返回数据被截断时禁止前端计算全量合计；请让查询返回合计行，或调整查询保证完整明细。
- 非笛卡尔图也读取相同数字格式和成熟度状态；仪表不能把缺失值伪造为0。
- 配置不包含SQL权限或数据接入，仍遵循现有查询权限；`report`只负责展示与显式计算。

## 7. 验证方式与改动边界

持久回归仅验证输出：`packages/console/src/lib/report.test.ts`、`apps/workbench/src/chart-spec/report.test.ts`，覆盖数字格式、异常优先级、零分母显示、成熟度标注、pp、双轴、颜色、目标线、合计与配置解析。另需通过 workbench/admin 的类型检查、生产构建及 Go 数据/看板服务现有回归。

Measure 分组、聚合默认值、拖拽、图种槽位、query/SQL 构建、表单回读均保留最新 main。`dashboard.ts` 只有 `asChartPanel` 透传 `report` 的一行增量；公共 `figure` 不变，规范格式限定在输出专用 `dashboardFigure`。

不提交 mock API、测试页面、dev 路由、seed、测试数据库数据、浏览器辅助文件、本地运行配置或测试时的产品逻辑修复。输出异常判断依据已有查询结果，不补写查询。需要额外输入时由用户配置原有查询返回它们。

上线前使用真实前后端与隔离数据库验证：既有面板默认外观、用户原有 Measure 操作、按返回 key 设置输出规则、保存刷新。不得将旧测试分支验证结果当作此干净分支的 E2E 结果。
