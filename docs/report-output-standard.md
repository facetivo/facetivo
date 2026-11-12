# 看板统一输出规范

## 1. 只有原有的一套 Measure

Admin 的 Dataset Measure 是唯一指标来源。查询与原有 Measure 表达式负责计算实际数值；前端只渲染后端已经返回的结果。

不存在 `panel.report`、`report.metrics` 或另建的报表指标体系，也没有“启用规范”开关。所有表格、透视表、数字卡、图表轴、标签、tooltip 和仪表盘统一使用同一条展示链路。

主分支的 Measure 选择、聚合默认值、拖拽、查询构建和图种能力保持不变。本次不新增前端 CPI/ROAS、环比、百分点差、合计、占比或达成率计算；需要这些实际数值时由已有后端查询/Measure 返回。

## 2. 配置在 Admin 的原有 Measure 上

展开 Admin → Dataset → Measures 中的指标，在“数字展示”中配置。配置存为同一条 measure 的 `format` 元数据，不修改 `expression`。

| 字段 | 含义 |
|---|---|
| `unit` | `none`、`currency`、`percent`、`pp`、`short`、`bytes`、`duration`、`scientific` |
| `currency` | 三位币种代码；金额默认 USD，界面语言不会改变币种 |
| `decimals` | 0–6 位小数；仅显示舍入，不回写实际数值 |
| `fixedDecimals` | 是否保留末尾零，例如 `$1.00` |
| `scale` | percent/pp 的后端存储单位：`ratio` 为比例，`percent` 为已转换的百分数/百分点 |
| `sign` | `auto` 或 `always`；正数可显式加 `+`，0 不加号 |
| `direction` | 已返回正负变化的展示颜色：`increaseGood`（CL）或 `decreaseGood`（CLi） |

示例：

- 消耗：`{"unit":"currency","currency":"USD","decimals":0}` → `$47,130`。
- Install：`{"unit":"none","decimals":0}` → `154,495`。
- CPI：`{"unit":"currency","currency":"USD","decimals":2,"fixedDecimals":true}` → `$1.00`。
- ROAS：`{"unit":"percent","scale":"ratio","decimals":1}`：后端 `0.125` → 展示 `12.5%`；图表数据仍为 `0.125`。
- 后端已计算的相对环比：`{"unit":"percent","scale":"ratio","decimals":0,"sign":"always","direction":"increaseGood"}`：后端 `0.05` → `+5%`。
- 后端已计算的百分比变化：`{"unit":"pp","scale":"percent","decimals":1}`：后端 `-2.5` → `-2.5pp`。前端不再相减两个 ROAS。

空值、NaN、无穷大展示为 `-`，原始返回值不修改。不猜字段名或业务原因，不根据最终数值推断“新增/低基数/未成熟”。这些业务状态必须由后端返回，不能在输出层重新判断并生成实际指标。

## 3. 统一生效链路

1. `dataset_measures.format` 存储展示元数据；旧指标默认 `{}`。
2. 数据集详情和 shape 返回原 Measure 的 format。
3. 后端查询编译仅透传选中 Measure 的元数据。实际 SQL、参数、查询 rows 不变。
4. 回答的 `formats` 以返回列的 alias 为 key；直连的 SQL alias、嵌套查询 alias 保留元数据，不按名字猜测。结构化面板先展开成 SQL，因此另按原选择的 Measure 身份透传格式，仍不修改语句或执行结果。
5. 格式仅由渲染回调转换成字符串；不改 `rows`、ECharts `series.data` 或数据范围。

表格、数字卡、图表和透视表优先采用后端返回的 Measure format。没有 Measure 格式时保留已有面板 `format` 作为兼容回退，未配置则使用规范普通数字。一个 Measure 不需要在每个 panel 重复配置。计算出新表达式的 SQL 不盲目继承原 Measure 的格式，因为它是不同结果。

## 4. 样式

表格统一蓝底表头、8px 间距、斑马纹、hover、名称列左对齐、缺失灰色和正负颜色。ECharts 使用统一色板、grid、图例、轴文字、柱圆角、折线及深蓝 tooltip。

这次只修改原有图形的视觉和显示回调，不新增系列、不生成合计行、不增加目标达成数值、不改变图种、data、轴范围。主分支已有的图表数据处理不在此次格式变更中改写。

## 5. 迁移与验证

API 需要先运行 `20261111190000_measure_format.sql`，为现有 measure 表增加 JSONB 格式列，再更新前端。不会新增指标表或更改现有表达式和业务数据。

回归覆盖：元数据合法性、SQL 与嵌套 alias、加格式前后编译 SQL 完全相同、缓存回答/rows 不修改，以及所有图种 data 与范围不修改。Admin/workbench 类型检查、生产构建和 Go 数据/看板测试需通过。

不提交 mock API、测试环境配置、seed、测试页面或对原有指标交互的临时修复。
