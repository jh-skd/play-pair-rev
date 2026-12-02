# Play Pair 主要演示拍摄与操作手顺（Part 3 · 中文审阅版 / 英文界面实机演示）

> **文档定位与语言约定**：
> - 本稿为**中文审阅版**（方便组内与个人审核），严格对齐 `docs/report-v4/`（v4 技术报告）与实机代码。
> - **最终 JC2001 汇报视频与 PPT 将全文使用英文**，本审阅版确认定稿后将同步译为全英文正式录制版。
> - **实机演示界面语言统一为 `English`**，因此演示稿中的**界面按钮/标签文案与输入框提示词保留原样英文**，操作指令与审阅旁白使用中文。
> - **素材与剪辑策略（宁多勿少）**：每场戏已标明 **`[必留]`**、**`[建议保留 / 高分补强]`** 与 **`[可剪]`**。录制时建议按全量顺序拍完，后期若总汇报（PPT + 演示）超过 **14:30**（课程硬上限 **15:00**），直接按文末「后期剪辑指南」裁剪。

---

## 零、录前准备清单（Pre-Flight Checklist）

### 1. 四人出镜 / 配音与浏览器会话映射表（JC2001 全员参与对齐）

> **均衡参与与出镜说明**：录屏可由指定操作员按分工实操，或由 1 名熟手统一操作屏幕、4 位成员按此表分段配音并保持对应讲者摄像头画中画出镜，确保评委清楚看到 4 人均衡参与。

| 成员 | 负责 PPT 环节 | 负责 Demo 场次与对应会话 | 剪后目标时长（全量参考） |
|---|---|---|---|
| **`成员 1`** | **Part 1**：幻灯片 1（封面 ~20s）、2（问题与原型/产品对比 ~45s）、3（目标、三阶段方案与原则 ~50s） | **第一幕 + 第二幕前半**（**会话 A 发起人**）：`Scene 1.1–1.3`、`Scene 2.1`（剪后 ~1:25 / 全量 ~1:45） | **约 3:20**（全量约 3:40） |
| **`成员 2`** | **Part 2 前半**：幻灯片 4（过程模型、契约优先与需求/用例建模 ~55s）、5（4+1 视图、模块化单体与模式取舍 ~60s）、6（可控 AI 与四层信任隔离 ~60s） | **第二幕后半 + 第三幕前半**（**会话 B 受邀成员**）：`Scene 2.2`、`Scene 3.1`、`Scene 3.1b`（剪后 ~0:55 / 全量 ~1:10） | **约 3:50**（全量约 4:05） |
| **`成员 3`** | **Part 2 后半**：幻灯片 7（协作协商、硬约束与并发控制 ~60s `[核心 / 必留]`）、8（多源防退化地名与随行工作台 ~45s `[后期可剪]`）、9（零信任安全、配额与审计 ~45s `[后期可剪]`） | **第三幕后半核心高光 + 第四幕**（**会话 A ↔ B**）：`Scene 3.2–3.5`、`Scene 4.1–4.4`（剪后 ~2:15 / 全量 ~3:05） | **约 3:15**（全量约 5:35） |
| **`成员 4`** | **Part 2 收口 + Part 4**：幻灯片 10（五层验证、真实 PG17 集成与并发/软失效基准 ~65s `[核心 / 必留]`）、11（结论与诚实边界 ~55s）、12（基于软件演化理论的未来工作 ~50s）、13（参考文献与致谢静默页 ~5s） | **第五幕**（**会话 C 管理员后台**）：`Scene 5.1–5.3`（剪后 ~0:55 / 全量 ~1:00） | **约 3:50**（全量约 3:55） |

> **总时长目标**：全量未剪约为 **17:15**（PPT 10:15 + Demo 7:00）；按 PPT 附录 B 与本文第六幕剪去可剪片段及纯等待停顿后，全片精准落在 **14:15**（稳居 **14:00–14:30** 区间，严守 **15:00** 课程硬上限），其中 Demo 部分剪后目标约为 **5:30**。

### 2. 三个浏览器会话准备
准备三个**完全隔离**的浏览器会话（建议用 Chrome Profile 1 / Chrome 无痕窗口 / Edge 或 Firefox），画面右上角语言统一切为 **`English`**：
- **会话 A（发起人 Organiser）**：已登录普通账号，用于发起深圳行程、发布 `V1`、发邀请、AI 起草建议、应用并对比版本。
- **会话 B（受邀成员 Member）**：在打开邀请链接前**保持未登录状态**；提前把 B 的邮箱密码记在备忘录（剪辑时把登录输密码片段剪短或遮罩）。
- **会话 C（管理员 Admin）**：预先在独立窗口登录好管理员账号（右上角可见盾牌图标），停留在首页或直接待命，切过去即点 `Admin console`。

### 3. 实机踩点必须提前确认的 6 件事
1. **日期选择**：日历中选未来的一个周末（示例用 `December 5`–`December 6`；若录制当天该日期已过期不可选，顺延到下一个可选周末，**全程保持同一组日期**）。
2. **剧本杀建议必有差异（关键防翻车）**：先在测试项目试跑一遍下文 `Scene 3.2` 的英文提示词，确认 AI 生成的 `Change preview` 确实修改了第 2 天下午的东门老街安排且按钮可公开；若试跑返回空差异，直接使用第六幕「兜底方案」改为手动创建建议。
3. **高德步行两点提前试跑（关键防翻车）**：正式录制前先核实该深圳行程里已有至少**两个已精准定位的地点**，用 `Check walking` 试算一次，确认能正常返回真实米/公里数和分钟数（避免现场出现未定位或超距报错）。
4. **出镜与隐私规范（JC2001 要求）**：
   - 课程要求 MP4 中必须出现汇报人，建议摄像头画中画固定在**左下角**（避开顶部导航、右上角管理员盾牌和右下角操作按钮）。
   - 密码、完整邀请链接/token、管理员若点击 `Create code` 产生的一次性明文注册码，**务必在画面中打码或剪掉**。
5. **硬性约束数值核对（关键防拦截）**：`Scene 3.1b` 在 `Negotiation workspace` 登记的硬性约束（如团队最高预算上限 `Max budget` 或必去地 `Required destination` 设为 `Shenzhen`），必须与当前深圳计划及 `Scene 3.2` 剧本杀改版完全兼容——例如将预算红线设在略高于当前及改版后总预算的合理数值，或直接登记必去地 `Shenzhen`，确保 `Scene 3.4` 点击 `Apply suggestion` 时能够顺利通过服务端硬约束终审，而不发生意外拦截。
6. **审计日志样本提前准备（Scene 5.3 防空表）**：开拍第五幕前，先用测试管理员账号在后台确认已有至少一条带前后值变更的 `Audit log` 记录（例如曾把每日配额从 `30` 调到 `50` 的 `admin.ai_config.updated` 事件），避免现场点击 `Refresh audit log` 时列表为空或仅剩无关记录。

---

## 第一幕 · 从一句话到不可变初版 `V1`（成员 1 / 会话 A）`[必留]`

> **本幕目标**：展示「低门槛冷启动 + 单次一题引导 + 非阻塞暂定假设 + 事实待核实标注 + 不可变 `V1` 发布」。

| 场次 / 标记 | 操作人 & 精确操作步骤 | 画面停留与焦点 | 中文审阅旁白（定稿后译英文） |
|---|---|---|---|
| **Scene 1.1**<br>`[必留]`<br>创建出行 | **成员 1 / 会话 A** 在 `Home` 点击 `New chat`。在弹窗 `Chat topic` 中输入：<br>`Walk around Shenzhen this weekend with 4 classmates`<br>点击右下角绿色 **`New chat`**。 | 停在输入框原句 1–2 秒，随后切入聊天页。 | *（严格承接 PPT 幻灯片 10 结尾）*<br>「谢谢。下面进入现场演示：四位同学计划这个周末去深圳逛逛，但目前只有一句模糊的想法。在首页，发起人直接新建对话，把这句话作为起点输入系统。」 |
| **Scene 1.2**<br>`[必留]`<br>单题引导与生成草案 | **成员 1 / 会话 A** 依次完成引导卡片：<br>1. 日期卡：先点周末第一天，再点第二天 → 点 **`Confirm dates`**；<br>2. 人数与预算：选 **`Small group of 3–4`**，选 **`CNY 500–1,000 per person, a bit more comfortable`**；<br>3. 地点偏好：选 **`Old town and street food`** 与 **`Arts and creative spaces`** → 点 **`Confirm choices`**；<br>4. 点击 **`Generate the plan now`**。 | 保留日期高亮、多选勾选、点击生成 3 个清晰镜头；AI 等待过程后期剪短至 1.5 秒。 | 「Play Pair 不会一上来就要求填写繁琐的大表单，而是每次只通过一张结构化卡片聚焦一个未知维度——依次确认日期、人数、预算档位和活动偏好；如果有拿不准的细节，也随时可以交给 `Not sure yet — let AI decide`。收集完毕后，我们直接触发完整草案生成。」 |
| **Scene 1.3**<br>`[必留]`<br>审阅假设并发布 `V1` | **成员 1 / 会话 A** 点右侧底部 **`View full plan and assumptions`**。先展示行程概览（天数、人数、估算总预算），向下滚动指认 **`AI assumptions`**（说明暂定假设不阻塞发布）与 **`Needs verification`** / **`To verify`** 标记。滚到计划底部点击 **`Publish V1`**。出现发布成功提示后，点击 **`View trip`**。 | 分别停 2 秒在概览数字、`To verify` 标签，以及底部发布按钮与成功状态条。 | 「生成出来的并不是一团自由文本，而是一份结构化草案。尚未拍板的主观猜测会被记为非阻塞的暂定假设，而缺少检索来源支撑的营业时间或价格则显式标为 `To verify`，绝不编造。确认概览无误后，发起人点击 `Publish V1`，将其冻结为不可变的团队初版基线。」 |

---

## 第二幕 · 限时邀请、脱敏预览与主动加入（成员 1 会话 A → 成员 2 会话 B）`[必留]`

> **本幕目标**：展示「隐私隔离（未加入看不到私人对话与行程细节） + 显式确认加入」。

| 场次 / 标记 | 操作人 & 精确操作步骤 | 画面停留与焦点 | 中文审阅旁白（定稿后译英文） |
|---|---|---|---|
| **Scene 2.1**<br>`[必留]`<br>生成邀请 | **成员 1 / 会话 A** 在已发布计划顶部栏点击 **`Invite friends`** → **`Generate trip invite`** → **`Copy link`**。（注意隐藏/遮罩完整链接 token。） | 拍到生成按钮与 `Copy link` 反馈提示即可。 | 「`V1` 基线锁定后，发起人生成一条有时效限制、且随时可吊销的邀请链接发给队友。」 |
| **Scene 2.2**<br>`[必留]`<br>访客预览并登录加入 | **成员 2** 切换到 **B 的未登录窗口**，粘贴打开邀请链接：<br>1. 停留展示只读预览页（`V1 · Published` / `Plan preview`）；<br>2. 点击 **`Sign in to join`** 完成登录（登录输入过程剪短）；<br>3. 回到邀请页点击绿色 **`Agree and join`**；<br>4. 进入共享行程后，停留展示顶部 **`Revision`** 编号、成员数，以及界面上方的 **`The organizer's first-draft discussion with the AI is not shown to members.`** 与 **`This is the current plan everyone edits. V1 stays unchanged.`** 横幅。 | 重点拍到“未登录仅见脱敏预览”、“显式点击 `Agree and join`”及两条隐私/基线提示横幅。 | 「队友在未登录状态下打开链接，只能看到一份脱敏后的 `V1` 只读摘要——系统提示也很明确，发起人早先和 AI 的初稿私聊不会暴露给其他成员。队友登录并显式点击 `Agree and join` 后，才会正式进入共享工作区；在这里，所有人围绕当前版本协作，而 `V1` 始终保持原封不动。」 |

---

## 第三幕 · 多人协同协商、硬约束、三态立场与版本演进（成员 2 会话 B ↔ 成员 3 会话 A/B）`[核心高光]`

> **本幕设计亮点**：由 **成员 2（会话 B）先发起讨论并登记硬性约束 → 成员 3（会话 A）用 AI 起草并公开建议 → 切换会话 B 显式点击 `Support`（展示三态立场分离）→ 应用建议（行锁校验与修订递增）→ 查看字段级差异对比与安全恢复入口**，完整演透核心多用户协作与并发保护闭环。

| 场次 / 标记 | 操作人 & 精确操作步骤 | 画面停留与焦点 | 中文审阅旁白（定稿后译英文） |
|---|---|---|---|
| **Scene 3.1**<br>`[建议保留 / 可压缩]`<br>成员 B 发起讨论 | **成员 2** 在 **B 窗口**点击顶部 **`Negotiation workspace`** → 进入 **`Discussion`**，输入并发送：<br>`Day 2 afternoon feels a bit plain—could we add a murder mystery game near Dongmen Old Street?` | 拍到 B 发送的消息气泡出现在共享讨论区（证明聊天不自动改计划）。 | 「接下来进入核心协作区。在 `Negotiation workspace` 中，受邀队友先在讨论区提议：第二天下午如果能加一场东门老街附近的剧本杀会更有意思。注意，普通的聊天消息永远不会直接修改共享计划。」 |
| **Scene 3.1b**<br>`[建议保留 / 高分补强]`<br>成员 B 登记硬性约束<br>（约 15 秒） | **成员 2** 停留在 **B 窗口**的 **`Negotiation workspace`** 需求区域（`Requirements`），新增一条**硬性约束（Hard requirement / Hard constraint）**（例如选择结构化约束设定高于当前总预算的合理红线，或设定必去地 `Shenzhen` 并填写简短说明后提交；具体按钮文案以实机为准）。 | 拍到硬性约束卡片成功生成并带有明确的硬约束标识（区分普通讨论与软性偏好）。 | 「同时，为了避免个人底线在后续改版中被冲掉，队友在这里登记了一条显式的硬性约束。Play Pair 把“可商量的软偏好/聊天”与“写路径强制校验的硬约束”严格区分开，而且已生效的硬约束只允许收紧、不允许放宽。」 |
| **Scene 3.2**<br>`[必留]`<br>A 用 AI 起草并公开建议 | **成员 3** 切回 **A 窗口**进入 **`Negotiation workspace`**，在修改建议框（`Plan change request`）输入英文指令：<br>`Replace the Day 2 afternoon Dongmen Old Street stroll with a murder mystery game near Dongmen Old Street, keeping the original time slot and all other activities unchanged.`<br>点击 **`Ask AI for a plan suggestion`**。<br>待 **`Change preview`** 出现且确认包含东门剧本杀改动后，先停 2 秒展示**私有待确认状态**，再点击 **`Confirm and share suggestion`**。 | 先拍私有预览状态（他人不可见），再拍公开后的 **`Public · Pending · AI suggestion`** 卡片。 | 「为了把队友的想法变成正式提案，发起人在 `Plan change request` 里让 AI 辅助起草一版局部改版。关键在于，AI 产出的方案最初只是作者私有的待确认草稿，其他队友完全看不见；只有作者亲自核对差异并点击 `Confirm and share suggestion` 后，它才会变成公开待议的建议。」 |
| **Scene 3.3**<br>`[必留 · 重点]`<br>成员 B 显式表态 `Support` | **成员 3** 切回 **B 窗口**（点击刷新或等待增量游标同步），看到公开建议卡片出现：<br>点击 **`Support`** 按钮，鼠标缓缓扫过 **`Supporters`**、**`Opponents`** 与 **`Undeclared members`** 三栏名单，以及下方的双句提示：`No position does not mean agreement. Support does not mean the whole group has finalized the plan.` | 给三态立场名单与双句免责提示特写 3 秒（呼应“沉默不等于同意”）。 | 「切回队友视角，查看这条公开建议后点击 `Support` 表态。可以看到，系统把支持者 `Supporters`、反对者 `Opponents` 和未表态成员 `Undeclared members` 分开统计，并且明确提示：未表态绝不等于同意，少数人支持也不等于全员已经定稿。」 |
| **Scene 3.4**<br>`[必留]`<br>应用建议并更新修订号 | **成员 3** 在 **A 窗口**（建议作者）点击公开建议卡片的 **`Apply suggestion`**（若弹出二次确认则确认）。等待状态变为已应用后，点击 **`View current plan`**（或切回当前计划），拍下顶部递增后的 **`Revision`** 编号及第 2 天更新后的剧本杀活动内容。 | 拍清应用前后修订号递增（如 `Revision 1 → 2`）与第 2 天新日程。 | 「共识明确后，点击 `Apply suggestion`。服务端会在数据库行锁内复核当前修订号以防静默覆盖——前面第 10 页的 50 并发基准已经验证过这种 `409` 冲突拦截——同时重新校验结构自洽与刚才登记的全部活跃硬约束，通过后才追加生成新的共享修订版本。」 |
| **Scene 3.5**<br>`[必留]`<br>对比历史修订与回溯入口 | **成员 3** 在 **A 窗口**进入 **`Negotiation workspace`** → **`History`**，找到应用前的旧修订，点击 **`Compare with current`**。鼠标先指左侧 **`Earlier version`**（原东门老街逛街），再指右侧 **`Later version`**（已改为剧本杀），最后把鼠标轻微悬停在上方 **`Restore this version`** 按钮 1 秒。 | 重点停留 `Daily schedule` / `Description` / `Place` 的红绿对比卡片，以及 `Restore this version` 按钮。 | 「最后在版本历史里，任何成员都可以把任意两版做字段路径级的红绿对比，清楚看到第 2 天行程与描述究竟改了哪里；如果后悔了，旁边就有 `Restore this version`，同样会在重新通过约束检查后以追加新版本的方式安全回溯。」 |

---

## 第四幕 · 前端伴随工作台（地图步行、灵感与本机工具）（成员 3 / 会话 B）

> **本幕目标**：展示 Play Pair 不是纯文本生成器，而是拥有真实高德步行计算、来源溯源和隐私分离工具的完整工作台。

| 场次 / 标记 | 操作人 & 精确操作步骤 | 画面停留与焦点 | 中文审阅旁白（定稿后译英文） |
|---|---|---|---|
| **Scene 4.1**<br>`[必留]`<br>地图联动与高德步行测算 | **成员 3** 切回 **B 窗口**当前计划页，点击右侧工作台 **`Map`** 标签；点选第二天日期标签筛选点位，点击一个编号标点看高亮；然后在下方 **`Walking distance`** 的 `From`、`To` 下拉框选中预先试跑好的两个已定位景点，点击 **`Check walking`**。 | 等到真实的 **`Walking distance`**（km/m）与 **`Estimated time`**（min）结果条滑入显示，停 2 秒。 | 「回到右侧的随行工作台：在 `Map` 标签里，成员可以按天筛选已核验的地图标点，并调用高德步行路径接口，在任意两个已定位站点之间实时核查真实的步行距离和预计用时。」 |
| **Scene 4.2**<br>`[可剪]`<br>灵感与修改参考回填 | **成员 3** 点右侧 **`Inspiration`** 标签，展示基于目的地/季节生成的小红书攻略直达按钮（`Search for this trip`）与引用来源卡片（`Sources cited by this trip`），鼠标悬停在 **`Use as edit reference`** 按钮上（或点一次展示自动回填效果，注意最后别误发）。 | 展示 3–4 秒即切走，节奏要快。 | 「`Inspiration` 面板会按目的地和季节生成攻略直达入口，标明行程引用的外部来源，并支持一键 `Use as edit reference` 把参考资料带入改版建议。」 |
| **Scene 4.3**<br>`[必留]`<br>本机私密便签、天气与本机开支（一镜到底） | **成员 3** 点右侧 **`Notes`** 标签：<br>1. 在 **`Notes & reminders`** 输入 `Bring a power bank before leaving`，停在 **`Saved on this device`** 与 **`Saved in this browser only; other members cannot see it.`**；<br>2. **向下滚动同一面板**，露出 **`Weather`**（预报/气候参考）和 **`Expenses`**（若方便顺手加一条如 `Escape room` / `320`）。 | 重点对准 `Saved in this browser only; other members cannot see it.` 提示文字，再一镜下滚带出 `Weather` 与仅存本机的 `Expenses`。 | 「在 `Notes` 标签下，出于隐私隔离设计，`Notes & reminders` 明确标明仅保存在当前浏览器本机，队友完全不可见；同一面板下方还集成了多源目的地天气参考，以及同样只存在本机浏览器的 `Expenses` 开支累加器，方便个人在出发前私密记账。」 |
| **Scene 4.4**<br>`[可剪]`<br>动画预演或 Markdown 导出 | **成员 3** 可选其一作 B-roll：点击 **`Preview`** → **`Play journey preview`** 看一眼逐站动画弹窗，或点顶部 **`Export`** 导出 `.md` 文件。 | 最多 5–8 秒镜头，剪辑时按需保留。 | 「出行前，团队还可以播放逐站 `Journey preview` 路线预演，或者一键把当前方案导出为便携的 Markdown 文档。」 |

---

## 第五幕 · 管理员治理：注册码、AI 配额、PoW 与审计日志（成员 4 / 会话 C）`[必留]`

> **本幕目标**：紧扣课程安全与非功能需求评分点，展示后台零信任准入与 AI 成本/防刷控制，并平滑交棒回 Part 4。

| 场次 / 标记 | 操作人 & 精确操作步骤 | 画面停留与焦点 | 中文审阅旁白（定稿后译英文） |
|---|---|---|---|
| **Scene 5.1**<br>`[必留]`<br>一次性注册码管理 | **成员 4** 切到预先登录的 **管理员会话 C**，点击右上角盾牌图标进入 **`Admin console`**。在 **`Registration code`** 区域点击 **`Refresh codes`**，鼠标指向卡片中的 **`Available`**、**`Used`**、**`Revoked`** 状态及有效期。 | 仅展示现有脱敏记录（如 `reg-...`，不含明文）。*（如要在测试环境点 `Create code`，务必后期遮掉一次性明文。）* | 「最后来看面向系统安全的 `Admin console`。平台采用一次性注册码控制准入，管理员可以查看 `Available`、`Used`、`Revoked` 等全生命周期状态，并随时不可逆地吊销未使用的注册码。」 |
| **Scene 5.2**<br>`[必留]`<br>AI 配额与 PoW 策略 | **成员 4** 向下滚动到 **`AI usage settings`**，鼠标依次扫过 **`Enable AI discussions`**、**`Daily discussions per account`**、**`Daily discussions across all accounts`**，以及下方的 **`PoW difficulty (bits)`** 和 **`PoW mode`**。 | 让两个每日配额框和 PoW 配置同框停留 2–3 秒。 | 「为了限制模型调用成本并防止自动化滥用，管理员可以全局启停 AI、配置单账号与全平台双层每日配额，并调节基于 Web Worker 的工作量证明（PoW）难度与触发模式。」 |
| **Scene 5.3**<br>`[必留]`<br>前后对比审计日志与交棒 | **成员 4** 继续滚动到 **`Audit log`**，点击 **`Refresh audit log`**，停在一条记录（优先选带有变更前后值如 `30 → 50` 的 `admin.ai_config.updated` 记录），指向操作者、时间与变更详情。 | 停在审计详情 2–3 秒后，平滑切回 PPT 第 11 页。 | *（严格交棒回 PPT 幻灯片 11）*<br>「每一项高权限操作——包括吊销注册码与调整 AI 配额——都会原子写入带变更前后值的审计日志。至此，核心协作流程与后台治理已演示完毕，下面我们进入结论与未来工作。」 |

---

## 第六幕 · 实机兜底预案、文案核对表与后期剪辑指南

### 1. 实机文案核对表（录制前 10 秒快速对照）
> 不同部署版本的英文按钮微调如下，**以你们实际录屏环境的屏幕文字为准**，念旁白时顺着屏幕念即可：

| 流程位置 | 常见/已核对文案（来自代码、OpenAPI 与最新截图） | 早期试跑稿曾用文案 / 实机核对提示 |
|---|---|---|
| 发布 `V1` 按钮 | 完整计划最底部 **`Publish V1`** | 已有明确文案 |
| 隐私与基线提示横幅 | **`The organizer's first-draft discussion with the AI is not shown to members.`** / **`This is the current plan everyone edits. V1 stays unchanged.`** | 已与 [fig-1-4](screenshots/fig-1-4-notes-weather-expenses.png) 核对一致 |
| 协商区需求 / 硬约束入口 | `Negotiation workspace` 内的需求表单（对应 `Requirements` / `Hard requirement` vs `Soft preference`，含结构化约束如 `Max budget` / `Required destination` 等） | **踩点必核**：以实机界面按钮与下拉选项英文标签为准（确保选对 `Hard` 约束档位） |
| 协商区 AI 改版入口 | **`Plan change request`** + **`Ask AI for a plan suggestion`**（共享计划页另有 **`Edit with AI`**） | 早期曾用 `AI chat` + `Send to AI` |
| 协商区手动建建议入口 | **`Create plan suggestion`**（共享计划页另有 **`Edit plan`**） | 早期曾用 `Edit manually` |
| 三态立场与提示语 | **`Support`** / **`Oppose`** / **`Withdraw position`**；**`Supporters`** / **`Opponents`** / **`Undeclared members`**；底部双句提示 **`No position does not mean agreement. Support does not mean the whole group has finalized the plan.`** | 已与 [fig-3-3](screenshots/fig-3-3-negotiation-stances.png) 100% 核对一致 |
| 本机工作台隐私提示 | **`Notes & reminders`**（`Saved on this device` / `Saved in this browser only; other members cannot see it.`）与同一面板下方 **`Weather`**、**`Expenses`**（仅本机存储） | 已与 [fig-1-4](screenshots/fig-1-4-notes-weather-expenses.png) 100% 核对一致，**绝不可误称为多人共享工具** |
| 管理员面板全部按钮 | `Admin console`、`Refresh codes`、`AI usage settings`、`Audit log`、`Refresh audit log` | 已与 [fig-5-4](screenshots/fig-5-4-admin-console.png) 100% 核对一致 |

### 2. 常见故障现场兜底预案
- **兜底 A · AI 建议返回空差异 / 超时**：立即改点 **`Create plan suggestion`**（或 **`Edit plan`**）手动把第 2 天下午东门老街条目改成剧本杀并保存为建议，随后的「确认公开 → B 点 `Support` → `Apply suggestion` → 版本对比」**完全不变**。对应中文审阅替换旁白（定稿后译英文）：
  > 「这里由发起人手动起草一条结构化改版建议。和 AI 辅助草稿一样，它最初也是作者私有的待确认草稿，只有作者审阅差异并公开分享后，团队才能看到并表态。」
- **兜底 B · 个别地点未能精确定位导致 `Check walking` 无法选两个点**：在 `Places` 面板点击“手动搜点/坐标”快速绑定两个深圳地标（顺便还能口头展示系统“宁可标记未确认也不乱标市中心”的防退化特性），或者改用**预先准备好的完整深圳备份项目**续拍第四幕。
- **兜底 C · `Scene 3.1b` 硬性约束数值误设太紧导致 `Scene 3.4` 被拦截**：在 `Negotiation workspace` 中直接撤回该条过紧的硬约束，重新提交一条与剧本杀改版兼容的硬约束（如必去地 `Shenzhen`），随后再点 `Apply suggestion` 续拍即可。

### 3. 后期剪辑指引（保底删减顺序）
1. **必须保留的 6 个结果定格镜头**：
   - `V1` 发布成功横幅；
   - `B` 未登录只读预览 + `Agree and join` 后进入共享页（含隐私隔离横幅）；
   - `B` 在 `Negotiation workspace` 成功登记的一条硬性约束（`Scene 3.1b`）；
   - `Public · Pending · AI suggestion` + `B` 点击 `Support` 后的三态人数统计与双句免责提示；
   - `Apply suggestion` 后递增的 `Revision` 编号 + `Earlier version` / `Later version` 差异对比；
   - `Check walking` 真实步行结果 + `Admin console` 审计日志前后数值。
2. **剪短技巧**：账号登录输密码、AI 思考动画等待、切浏览器窗口这三类纯等待镜头，全部剪到 **1–1.5 秒**；单这三项就能省出 **40–60 秒**。
3. **超时裁剪顺序（目标剪后演示约 `5:30`，与 PPT 配合使全片精准落在 `14:15`）**：
   - **第 1 刀**：剪掉 `Scene 4.4`（动画预演 / 导出 B-roll，约省 20 秒）；
   - **第 2 刀**：剪掉 `Scene 4.2`（`Inspiration` 面板，约省 20 秒）；
   - **第 3 刀**：压缩各幕账号登录输密码、AI 思考等待与窗口切换镜头至 `1–1.5s`，并把 `Scene 3.1`（B 在聊天发消息）与 `Scene 1.2`（问答选项细节）各紧缩 `10–15s`（保留结果画面，累计约省 50 秒）；
   - **第 4 刀（仅极端超时触发）**：**`Scene 3.1b`（硬性约束登记）尽量保留**；只有在剪掉上述片段后总片仍接近 15:00 上限时，才考虑把 `Scene 3.1b` 压缩到 8 秒内；
   - **底线原则**：务必完整保留 `Scene 3.3`（B 点 `Support` 三态立场）、`Scene 3.4`（应用建议与修订递增）、`Scene 3.5`（版本对比）、`Scene 4.1`（高德步行测算）与 `Scene 5.1–5.3`（管理员治理与审计）。
