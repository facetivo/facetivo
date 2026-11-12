# 看板输出规范：逐文件改动说明

## 当前范围

- 分支：`feat/dashboard-output-styles`。
- 对比基线：分支与 main 的共同祖先 `b4e7274`。
- 本清单描述截图要求之后的 panel-only 修正，取代旧版本 `fe0aade` 的 Measure 格式方案；版本以包含本清单的提交为准。
- 核心边界：Dataset ask/compiler 只负责原有语义取数；显示格式绑定 `panel.format`，不改原始数据。
- 当前共 22 个文件有净改动，包含这份文档、panel格式组件/测试和卡片布局组件/测试，以及预览布局修正。版本以包含本清单的提交为准。没有代码片段。

## 一、统一视觉和渲染

### 1. `apps/workbench/src/app.css` — 修改

增加统一表格表头、间距、斑马纹、hover、首列对齐、缺失灰色和变化颜色，以及图表白色背景。看板只保留外卡边框，去掉内部scroll/表格重复圆角边框和撑满高度，内容模式按自然高度显示；移动端使用自然行高。修正Edit panel预览横向工具栏挤压图表的零宽问题。只控制视觉，不产生数据、合计或业务状态。

### 2. `apps/workbench/src/chart-spec/Chart.tsx` — 修改

接收当前面板各系列的显示格式和语言，用固定规范色板构建原图形，再叠加纯视觉和格式回调。实例生命周期、点击、resize及原系列数据保持原有实现。

### 3. `apps/workbench/src/chart-spec/ChartCard.tsx` — 修改

数字卡、图表和透视表从当前 `panel.format` 解析对应返回列的显示规则，不再读取查询回答的 formats。原请求、缓存键、取数、图种和数据整形函数不修改，格式不进入查询请求。

### 4. `apps/workbench/src/chart-spec/Number.tsx` — 修改

数字卡使用统一格式器显示已有值，支持单位、精度、固定小数、正负号和颜色。缺失显示短横线；不计算CPI、环比或其他指标。

### 5. `apps/workbench/src/chart-spec/Table.tsx` — 修改

逐列解析面板的格式覆盖或默认值，统一数字与颜色展示。分页逻辑保留，原回答行不修改，不生成合计。

### 6. `apps/workbench/src/chart-spec/format.ts` — 修改

新增看板专用格式器，原公共格式器保留。支持千分位、美元/其他币种、百分比、pp、大小/时长换算、缩写、小数位和符号；单位转换只产生文字，不回写原始值。

### 7. `apps/workbench/src/chart-spec/spec.ts` — 修改

扩展原 PanelFormat：支持pp、固定小数、正号、比例单位、颜色方向及按返回列配置的 fields。面板/chart fence解析校验纯显示属性，并保留原整体格式的兼容解析；图种、Measure槽和查询规格不修改。

### 8. `apps/workbench/src/chart-spec/style.ts` — 新增

集中提供ECharts规范色板、轴、grid、图例、柱/折线视觉和tooltip。根据面板选择的返回列key读取panel格式；散点按原series列、雷达按同一指标序列使用格式。仅修改显示回调和颜色，不改data、图种或数值范围，不计算占比/合计/达成率。

## 二、面板格式配置

### 9. `apps/workbench/src/pages/dashboards/FormatEditor.tsx` — 新增

纯UI显示格式编辑器，可选择面板默认或具体返回列，并设置单位、精度、币种、比例单位、固定小数、正号和颜色方向。可以删除某列覆盖、恢复面板默认。组件没有API调用或Measure定义。

### 10. `apps/workbench/src/pages/dashboards/ExplorePage.tsx` — 修改

替换原有面板格式设置区域并引入FormatEditor。SQL面板的列来自已有回答，数据集面板的key来自已有query的select；沿用原preview/Apply/Save流程，不新增取数。Apply只额外保留原面板viz中的高度模式，避免改数字格式后丢失手动卡片尺寸。原Measure分组、默认聚合、Measure拖拽、query构建和表单回读不修改。

### 11. `packages/console/src/lib/number-format.ts` — 新增

定义纯显示的NumberFormat及绑定面板的PanelNumberFormat；列覆盖完整替代默认值。提供面板格式解析、前端合法性校验以及已返回正负值的颜色判断；拒绝公式、分子分母、合计和嵌套字段配置。

### 12. `packages/console/src/types.ts` — 修改

把原DashboardPanel.format扩展为共享PanelNumberFormat；面板viz增加纯布局的heightMode，用于保存自动内容高度或用户手动固定高度。DatasetMeasure、DatasetShape和DatasetAnswer恢复原有定义，没有format元数据或formats响应字段。

### 13. `packages/console/src/i18n/locales/en.ts` — 修改

新增面板默认/列格式、单位转换、精度、正号和颜色的英文标签与说明，明确显示配置不改变数据集或取数。新增固定卡片恢复内容高度的入口文案，撤回原Admin Measure数字格式文案。

### 14. `packages/console/src/i18n/locales/zh.ts` — 修改

新增对应中文面板格式说明、选项和“卡片适应内容高度”入口；明确像Excel一样同一数据可在不同面板独立显示，不修改指标定义。

## 三、回归与文档

### 15. `apps/workbench/src/chart-spec/style.test.ts` — 新增

验证统一金额/比例/符号与配色、同一回答在两个面板独立显示，以及原始回答、图种、系列data和范围不变。补散点列重排、split与雷达的面板格式映射用例。

### 16. `apps/workbench/src/chart-spec/panel-format.test.ts` — 新增

验证旧面板格式兼容、新列格式校验与错误定位、别名、自有属性和SQL/数据集面板往返。验证只修改format不会改变buildQuestion结果，并拒绝任何计算配置。

### 17. `docs/report-output-standard.md` — 新增

更新为panel显示契约、配置入口、默认与列覆盖的规则、单位转换示例、数据不变和验证边界。删除Measure存储、compiler格式透传和数据库迁移要求。

### 18. `docs/dashboard-output-change-list.md` — 新增

本逐文件说明，描述截图要求后的当前净改动及被撤回的旧实现，不包含代码片段。

## 四、卡片布局

### 19. `apps/workbench/src/pages/dashboards/DashboardGrid.tsx` — 修改

通过ResizeObserver测量标题和自然内容高度，使用统一有效布局设置卡片跨度和位置，不观察被撑满的外卡形成反馈循环。自动测量不请求保存或取数；拖拽期间冻结测量，碰撞预览使用完整布局。用户resize保存固定高度，并提供恢复内容高度入口；移动端不回写桌面测量。内容层只承担测量与伸缩，没有额外边框。

### 20. `apps/workbench/src/pages/dashboards/DashboardPage.tsx` — 修改

通过引用接收当前实际几何，拖拽碰撞使用这份布局；用户Save时只把有效x/y/w/h和原面板数据一起保存，并使用原看板网格规格。自动布局不直接写后端、不把查询、格式或实际数值加入新流程。已有版本冲突与Discard机制保留。

### 21. `apps/workbench/src/pages/dashboards/layout.ts` — 新增

把测得的像素高度换算为整数网格跨度，再复用原repack压紧垂直空洞。保留手动固定高度和当前列数，不改面板SQL、Measure、格式、图种或业务值。

### 22. `apps/workbench/src/pages/dashboards/layout.test.ts` — 新增

验证短卡收缩、长内容推开后续行、无重叠、固定尺寸保留、恢复内容高度、自定义网格及未测量占位。断言原面板对象不被修改，SQL和显示格式完全不变。几何回归不代替真实浏览器布局验证。

## 五、已撤回、最终不再有净改动

以下相对基线全部恢复原样，不属于上面的文件净改动：

- Admin Measure编辑器 `packages/console/src/components/dataset/MeasureTable.tsx`。
- 后端 `server/internal/business/data/compiler.go`、`dataset.go`、`dataset_tools.go`、`datasets.go`、`query.go`、`snapshot_test.go`。
- 后端 `server/internal/business/dashboards/http.go`。
- Domain `server/internal/domain/dataset.go`、`query.go`。
- 原数据集时间Format、权限、表达式、查询、缓存和响应类型。

旧分支新增的两个后端 `measure_format.go`、对应测试及 `20261111190000_measure_format.sql` 已删除；最终不再有新增格式表列或迁移。无需执行数据库回滚，本次不对既有环境数据库做删除操作。

更早的 `report-data`、`report-option`、`ReportCell` 和独立指标规则保持已删除，未重新引入。

## 六、没有顺带修改的行为

原 `dashboard.ts`、`option.ts`、`panel_sql.go`、面板Domain及原Measure选择/拖拽/query构建保持基线。项目原有绘图整形并没有在本次重写；本次没有新增非格式业务计算。

格式只保存在原panel JSON，取数请求和cache key不含format。本次提交不包含本地服务配置、数据库测试数据、mock API或浏览器辅助文件。
