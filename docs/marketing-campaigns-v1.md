# 营销活动中心一期 · 三端实现契约 v1

本文件供 Go、frontend 管理端和 wsapi-front 三个分支共同实现与验收。下文标为新增的路径尚待实现。原型第二版仅参考布局，禁止导入名单、群资料、指标、示例账号或预置线上活动。只在本地使用隔离数据库和测试账号，代理指向本机后端或本地 mock，禁止连接生产、推送和发布。

## 已核实的边界

- sub2api 工作树与主工作区基线均为 `0eeced4f`，两处 AGENTS.md 在 Git 中内容一致。后端在 `backend/internal/server/routes/{admin,user}.go` 挂接独立路由与 handler/service/repository，复用现有依赖注入、限流、审计和合规校验。只新增可重复部署的迁移，保持旧客户端可用，回退时停投并保留历史。无默认启用项。
- 管理端仿照 `frontend/src/api/admin/announcements.ts`、`src/router/index.ts` 的公告管理，新增页面 `/admin/marketing-campaigns` 和菜单，使用管理守卫、既有布局和双语资源。在用户管理单独展示和修改免打扰。覆盖加载、空、失败、无权限、防连点、窄屏和两套主题。不要依赖 wsapi-front 的构建产物。
- wsapi-front 基线 `aa9b82de`，main 本地领先 1。原有未暂存 `src/components/AnnouncementCenter.vue` 的 .notice-badge 文字及 `BrandMark.vue` 的 .brand-flow 描边均由 #fff 改为 var(--on-accent)，必须保留。未跟踪 .claude/、.idea/、.superpowers/、prototypes/ 不动。沿用 `src/styles/main.css` 令牌、`src/i18n` 双语、`src/api/index.ts` 与 `types.ts`，仅经 HTTP 使用后端。
- 已有 `GET /settings/public`、`GET /announcements`、`POST /announcements/:id/read`、`GET /payment/coupons/unnotified`、`POST /payment/coupons/ack-notified` 保持原义。营销不读写公告已读、券状态、支付、发放与余额。旧服务缺营销接口时静默跳过，管理端提示接口不可用。

## 传输与对象

以下路径均相对 `/api/v1`。沿用 `backend/internal/pkg/response/response.go`，JSON 成功 HTTP 200 `{"code":0,"message":"success","data":{}}`。两个 Axios 客户端已解包一层，下文只写 data。分页 Page&lt;T&gt; 为 `{items:T[],total,page,page_size,pages}`，页码从 1 开始。ID 和计数为整数，时间为 RFC3339 带时区，服务端取时，存 UTC。日期边界、每日频率与趋势统一 Asia/Shanghai。Text 为 `{"zh-CN":"中文","en-US":"English"}`，发布时校验所有可见文案两种语言完整。禁止 HTML、脚本及自定义 CSS。

下例为完整 Input，可直接作为「新人福利票券」本地预览和三端测试夹具。创建草稿时允许 starts_at 为空，发布前选定实际开始时间。示例只在管理端选择模板时加载。

```json
{
  "name": "新人福利票券",
  "priority": 10, "starts_at": null, "ends_at": null,
  "audience": {
    "type": "new", "registered_from": null, "registered_to": null,
    "allowlist_enabled": false, "allow_user_ids": [], "exclude_user_ids": []
  },
  "trigger": {"type": "first_entry", "paths": [], "delay_ms": 1000},
  "frequency": {"type": "once", "interval_days": null, "max_impressions": 1},
  "creative": {
    "template": "ticket",
    "title": {"zh-CN": "新人福利", "en-US": "Welcome offer"},
    "body": {"zh-CN": "加入通知群，了解体验额度领取方式。", "en-US": "Join the community to learn how to request trial credits."},
    "mask_opacity": 0.5, "animation": "scale",
    "desktop": {
      "width": 480, "height": 400, "radius": 16, "asset_id": null,
      "image_action": null,
      "elements": [
        {"id":"group","type":"qr","x":0.35,"y":0.30,"w":0.30,"h":0.36,"action":{"type":"community"}},
        {"id":"join","type":"button","x":0.15,"y":0.78,"w":0.70,"h":0.12,"label":{"zh-CN":"查看社群","en-US":"View community"},"action":{"type":"community"}}
      ]
    },
    "mobile": {
      "width": 320, "height": 400, "radius": 16, "asset_id": null,
      "image_action": null,
      "elements": [
        {"id":"group","type":"qr","x":0.30,"y":0.30,"w":0.40,"h":0.32,"action":{"type":"community"}},
        {"id":"join","type":"button","x":0.10,"y":0.78,"w":0.80,"h":0.12,"label":{"zh-CN":"查看社群","en-US":"View community"},"action":{"type":"community"}}
      ]
    }
  }
}
```

Campaign = Input 加 `id,version,status,created_at,updated_at`。version 从 1 开始，每次写入递增。status 枚举 `draft/scheduled/active/paused/ended`。发布后按 [starts_at,ends_at) 动态判定，到点生效，无结束时间用 null。结束为终态，已发布活动到期即结束，包括暂停期间。修改不重置频控和统计。

## 管理接口（新增，已有查询除外）

所有管理请求经 adminAuth，沿用管理端权限、受限密钥约束和审计，普通用户禁止。下表 M = `/admin/marketing`，C = `/admin/marketing/campaigns`。路径变量 :id 对应活动、账号或素材 ID。POST/PUT 默认 JSON。

| 方法与路径 | 参数或请求体 | 成功 data |
| --- | --- | --- |
| GET C | page, page_size, search（名称）, status，均可省略 | Page&lt;Campaign&gt;，创建时间降序，同一时间 ID 降序，不含已删除活动。投放排序不变 |
| GET C/:id | 无 | Campaign |
| POST C | Input | Campaign，始终 draft |
| PUT C/:id | Input 加 version，完整替换，已结束禁止 | Campaign，保持发布意图，生效中修改须通过发布校验 |
| POST C/:id/status | `{version,action}`，publish 用于草稿发布或暂停恢复，pause 用于已发布，end 用于已发布或暂停，delete 仅限已结束（含自然到期） | Campaign，删除返回最后状态，保留曝光、统计和频控记录。版本或状态冲突 409，已删除 404 |
| POST C/:id/copy | `{version,name}` | 新 ID 草稿，复用内容、素材、规则及活动名单，清空起止时间，无历史 |
| POST M/resolve-users | `{identifiers:string[]}`，粘贴或文件解析的 ID/邮箱，逐个精确校验 | `{users:[{id,email}],errors:[{identifier,reason}]}`，按 ID 去重，错误 invalid 或 not_found，无写入 |
| GET M/opt-outs | page, page_size, search（ID 或邮箱） | Page<{id,email}>，仅免打扰账号 |
| PUT M/opt-outs | `{user_ids:number[],marketing_opt_out:boolean}` | `{user_ids,marketing_opt_out}`，校验全部后原子设置，重复设置结果相同 |
| POST M/simulate | 下述试投请求 | `{eligible:boolean,reason:string,creative:Creative或null}` |
| POST M/assets | multipart/form-data，单个 file | `{id,mime_type,width,height,size_bytes}` |
| GET M/assets/:id | 仅管理员预览 | 二进制原图 |
| GET C/:id/stats | from,to 为 YYYY-MM-DD，含首尾，可省略，默认最近 30 个自然日含今天 | 下述 Stats |

已有 `GET /admin/users/lookup?id=...` 或 `?email=...` 二选一，见 `handler/admin/user_lookup.go`。沿用 `GET /admin/users`、单查及 lookup 的管理用户 DTO，新增只读布尔 `marketing_opt_out`，默认 false。单人开关也用 PUT M/opt-outs。名单导入先解析，展示未命中及重复，确认后仅保存用户 ID，白名单开关与空数组分别保存。全局设置独立于活动，不从活动表单或复制操作覆盖。

试投用 `{user_id,campaign_id,config,at,path,login}`。config 为当前 Input，campaign_id 为正在编辑的活动 ID 或新建时 null，at 为模拟时刻，login 为是否刚登录。按假设已发布、空闲且新会话评估此配置，保留真实账号名单和该活动已有频控，草稿状态不拦截，未填开始时间返回 missing_start。命中返回 reason=eligible 及 config.creative，未命中返回首个原因和 null。管理端纯视觉预览无需试投。两者均不占位、不记事件、不调用真实动作。

错误沿用 HTTP 状态和 `{code,message,reason,metadata?}`，继承鉴权 401/403、合规拦截和限流 429。新增业务错误 400 MARKETING_INVALID（metadata.field 指字段）、404 MARKETING_NOT_FOUND、409 MARKETING_CONFLICT（版本、状态或占位失效，刷新后重试）、413 MARKETING_ASSET_TOO_LARGE、415 MARKETING_ASSET_INVALID。不得泄露其他账号记录。

## 投放判定与账号频控

1. 服务端从用户 JWT 中间件读取账号和 `ContextKeySessionID`。缺 sid 静默跳过。会话用于绑定占位和事件。频控按 (user_id,campaign_id) 跨设备计算，同次登录可收到不同活动，跨日可再次匹配每日活动。
2. 全局 marketing_opt_out 最高（opt_out，含复制和将来活动，不按企业类型批量推断），然后活动排除（excluded）。再校验时间窗口（not_started、ended）、基础人群（audience_mismatch）、白名单（allowlist_empty、not_allowlisted）。只选已发布生效的活动。试投跳过发布状态检查，按相同顺序返回原因。allowlist_enabled=false 忽略白名单，true 时取交集，空集零投放。系统公告等独立运行。
3. audience.type 为 all、new 或 registered_range。new 要求账号 created_at >= starts_at，registered_range 使用 [registered_from,registered_to)，要求两端有值且递增。使用账号注册时间，不能拿首次访问时间替代。
4. trigger.type 为 first_entry、login、page。first_entry 指活动生效后账号首次可展示的控制台入口（已鉴权 AppShell 子页，含 /dashboard 和直接深链），成功展示一次即止，搭配 once。login 仅成功登录后的第一次安全落地，含注册直接登录、二步验证完成、OAuth 成功，刷新令牌、恢复缓存和普通跳转不算登录。page 要求当前 route.path 精确匹配非空 paths，其他两类 paths=[]。同次进入可同时匹配多类，失败原因为 trigger_mismatch。
5. frequency.type 为 once（终身一次）、daily（自然日一次）、interval（距最近曝光的本地日期相差至少 interval_days 个自然日，正整数，其他类型该字段为 null）。max_impressions 为该账号该活动累计上限，正整数或 null 表示不另限，once 固定 1。先判上限 cap_reached，再判频率 frequency_limited。所有候选按 priority 数值降序、id 升序取首个。停用、编辑、恢复和清缓存均不清历史。

## 用户接口与事件（新增）

U = `/marketing`，全部挂 authenticated 组，沿用 JWT、BackendModeUserGuard、限流与审计。path 和 login 仅作场景信号，不影响账号权限和频控。真实请求不接受 user_id、sid、模拟时间、名单或任意指定的统计值。接口不下发受众、内部名称、名单、统计及失败原因。

前台安全页面首次就绪、重新进入或恢复可见时检查活动。未命中或弹窗关闭后等待 60 秒再次检查。周期检查不产生登录信号，不中断加载或已打开的弹窗。

| 方法与路径 | 请求 | 成功 data |
| --- | --- | --- |
| POST U/resolve | `{"path":"/dashboard","login":true}` | `{candidate:{id,version,delay_ms,creative}}` 或 `{"candidate":null}`，只读 |
| GET U/assets/:id | 素材 ID，验证关联活动已生效且账号符合该活动受众和名单 | 二进制原图，无权或未知返回 404 |
| POST U/claim | `{path,login,campaign_id,version,request_id}`，request_id 为每次尝试生成的随机 UUID，重试复用 | `{delivery_id,expires_at,remaining_ms}`，无资格或冲突返回 `{"delivery_id":null,"expires_at":null}` |
| POST U/events | `{"delivery_id":"opaque","type":"click","element_id":"join"}` | `{"recorded":true}`，重复成功返回 `{"recorded":false}` |

- resolve 后并行预载和等待非负 delay_ms，计时从当前安全入口就绪起算，示例约 1 秒。准备好再 claim。事务内按账号串行，重查会话、活动版本、最高优先级、名单和历史，只允许一个未过期占位。同一账号和 sid 重试已成功的 request_id 返回同一占位，不为重试续期或另发。delivery_id 为不可猜的随机字符串，绑定账号、会话、活动与版本。占位 30 秒，未展示自动失效，不计频控和统计。不同 request_id 并发只能有一个赢家。
- remaining_ms 为服务端判定时距原占位到期的剩余毫秒数。客户端用单调时钟从本次请求发出时算起，重试仍受首次请求起 30 秒的限制。每轮实际查券开始即暂停营销，直到查券、提醒与飞入结束。登录活动在占位后、展示前被打断，恢复后若无候选，仅同账号、同次登录、同落地页可在占位期满后再查询一次。
- 展示前再校验路由、前台状态、账号、无更高优先级弹窗和占位有效性。可见首帧立即发送 impression，事务内写唯一事件并将占位转为会话和账号曝光记录。曝光后仍可收同次点击和关闭，不因占位到期丢失。未曝光且占位过期返回 409，跨账号或跨会话返回 404。网络失败用原 delivery_id 重试，禁止重新打开以重发。
- type 仅 impression、click、close。唯一键 (delivery_id,type)，数据库唯一约束兜底，先处理重复再判断过期。click 必须带有效 element_id（整图用 image，票券自带复制和邀请用 copy、invite，均为保留名），其他事件省略。只有真实用户操作计 click，不把扫码图片加载当点击。主动关闭含系统键和 Esc，跳转、换页及被抢占不算主动关闭。立即关闭不等网络，客户端按曝光、交互顺序发送，未收到曝光的交互返回 409，先重试曝光再补交互。
- Stats 为 `{summary:Metrics,daily:[{date,...Metrics}]}`，按曝光所在日归属，升序补零。Metrics 含 impressions、clicks、closes、impression_users、click_users、close_users、click_rate、close_rate。人数按对应范围对 user_id 去重，汇总不累加每日人数。比率为点击或关闭次数除以曝光次数，0 到 1，分母为零返回 0。例，同一账号两次曝光，一次点击重试三次，一次主动关闭，统计为 2、1、1，三项人数均为 1，两率均为 0.5。界面明确点击不代表入群。

### 多活动投放（兼容原有单项接口）

- 登录用户以 JWT 会话调用 `POST /api/v1/marketing/center`，请求与 resolve 相同。响应 data 为 `{enabled:boolean,items:[{id,version,delay_ms,creative,automatic:boolean}]}`。无有效会话、非控制台路径或营销免打扰返回 enabled=false 和空数组。前端仅在 enabled 且有活动时渲染入口。只返回当前有效且受众匹配的活动，按优先级降序、同级 ID 升序，不返回内部名称或人群。automatic 另受触发、频控及占位约束。回看时重新查询。
- claim 可额外传 `mode`。省略时沿用单项首选校验。auto 按选中项复查自动触发和频控，manual 在主动选择时复查版本、状态和受众。已达频控的手动回看返回 `{view_only:true,delivery_id:null,expires_at:null}`，不追加曝光。其余成功占位照常上报 events。仅成为主画面的活动上报曝光，切换卡片不构成营销链接点击。未认证 401，非法参数 400 MARKETING_INVALID，其他错误沿用原契约。
- creative.card 为可选公开信息，含 title、summary（均为双语对象，允许留空）及 asset_id（可空）。不填时沿用主海报或公开文案。自动弹窗关闭后同一浏览器同账号本批活动当天不再主动弹出，新活动独立触发。

## 弹窗协调与社群

- 在 `src/layouts/AppShell.vue` 与 AnnouncementCenter、CouponArrivalHost 同级协调。优先顺序为必要提示和支付授权保护、重要公告、到账优惠券、营销。等待公告加载及 currentPopup 和退场、券初查及 arrivals、飞入动画结束。现有 `stores/coupons.ts` 的 checking 是私有变量，需最小暴露就绪信号或共享完成通知。不要代替用户确认券或标记公告已读。
- 只在前台安全页面展示。排除站外、公开页面、登录、授权回调及别名、/payment/result、支付处理中、收银台和已有 dialog、抽屉等。/wallet 和 /subscriptions 普通浏览可触发，进入结算即避让。切路由、换号、退出、卸载取消计时并丢弃过期异步结果，优先弹窗出现即让位。登录标记对应 `stores/auth.ts` 的 finishAuth 与 acceptOAuth 成功，等待优先项期间保留。营销失败不阻塞业务。
- 复用 `src/components/CommunityContact.vue` 选择与安全处理，读取 `GET /settings/public` 返回的 community_contact，按 sort_order 稳定排序，排除停用或无有效渠道项，优先 default_for 含 sidebar，否则首项。无 items 时兼容旧字段。顶栏默认 general 可能不同。保留现有侧栏、手机和顶栏入口。
- 票券直接呈现动态二维码，使用 qr_image_url 或通过 invite_url 动态生成，白底。group_number 有值才允许复制，手机提供安全邀请链接。缺单项隐藏对应动作，缺全部有效渠道时依赖社群的活动不展示、不占用次数。不得快照群号、邀请链接或二维码到模板。示例不承诺金额、入群结果或自动发券。

## 创意、素材和坐标

- 纯图模板 poster、cutout 和 custom 可留空标题与正文，整图链接可选。ticket、notice 和 image_text 发布时仍需完整双语文案。
- creative.template 固定枚举 ticket（票券分区与社群）、poster（全幅海报）、image_text（图文分栏或上下排）、notice（简约通知）、custom（自定义海报）、cutout（透明异形，保留 alpha）。不同模板有独立布局。内置预设可反复选择，从已存活动只复用 creative 或复制整个活动均可。海报、异形和图文发布须有图。title、body 均为 Text，纯图布局可用作无障碍说明。mask_opacity 在 [0,1]，animation 为 none、fade、scale 或 slide，遵循减少动效偏好。
- desktop、mobile 独立指定，视口宽度 <= 640 CSS px 选 mobile。两份布局均需保存。width、height 为正整数设计像素，比例由两者决定，radius 为非负像素。画布居中、等比缩小到可用区，预留安全边距及关闭键区域。图片在画布内居中 contain，不裁切，整图铺满时设计比例与图片一致。预览与实投使用同一计算。
- elements 为 button、qr、hotspot，id 在单布局内唯一，button 和 hotspot 需要双语 label，热点可用作无障碍标签。x,y 从设计画布左上角起，w,h 为宽高，均为相对**画布**的 0 到 1 小数，w,h>0、x+w<=1、y+h<=1。QR 保持正方形。拖动和缩放以实际画布边界逆算，不能包含预览容器边距。例，480×400 在 240×200 下，示例 group 左上为 (84,60)，宽高各 72。层级为系统关闭键、数组后项、前项、image_action。禁止点击冒泡双触发。关闭键在画布裁剪区外独立置顶，始终可见可点，无倒计时，支持键盘和焦点归还。
- image_action 可空，元素 action 必填。允许 `{"type":"community"}`（侧栏默认群）、`{"type":"internal","url":"/dashboard"}`、`{"type":"external","url":"https://example.org/"}`。qr 绑定动态社群或由安全目标生成。站内仅实际用户路由白名单，指定页仅 AppShell 已登录路由，取 path 无查询和片段。拒绝协议相对、反斜杠、控制符、凭证、危险 scheme 和任意跳转参数。外链为绝对 HTTPS，新窗使用 noopener noreferrer。服务端和两前端均校验，预览禁用真实跳转。
- 一期采用独立 PostgreSQL 素材表存不可变 ID、MIME、字节数、尺寸及 bytea，活动只存 asset_id，复制共享。无需生产对象存储凭证，不混用生成图、发票和视频上传。PNG、WebP、JPEG 静态图片，单文件上限 5 MiB，单边最多 4096 像素，按内容校验格式、尺寸和可解码性，拒绝 SVG、动画及伪装文件。读取返回正确 Content-Type、nosniff、私有缓存，前端通过鉴权客户端取 blob，释放对象 URL。不得把二进制塞入列表、日志或本地配置。

## 分支验证与交接

| 分支 | 必测场景与命令 |
| --- | --- |
| Go | handler、service、数据库并发和鉴权测试。覆盖起止及注册边界、跨日、双设备并发、同 sid 刷新、事件乱序和重放、免打扰覆盖复制、空白名单、试投零写入、素材越权、非法链接和统计分母。核查 backend/internal/server/api_contract_test.go。backend 下对改动文件 gofmt，运行 `go test ./...`、`go test -tags=unit ./...`、`golangci-lint run --timeout=30m ./...`、`go test -tags=integration ./...`（Docker 隔离 PostgreSQL/Redis），构建服务端并核对依赖注入。 |
| frontend | 校验模板、复制草稿、定时状态、名单解析和免打扰、试投、拖放边界、图片上传错误和指标。运行 `pnpm --dir frontend run typecheck`、`test:run`、`build`，再在 backend 执行 `go test -tags embed ./internal/web`。 |
| wsapi-front | 测登录、公告和券慢响应、隐藏页、换号取消、支付避让、动态群及旧设置、关闭和事件重试。运行 `npm test`、`npm run build`，按 AGENTS.md 核对主题颜色。 |
| 联调 | 两前端在本机浏览器核验桌面和手机、浅深色、双语、六套布局、长文案、缩放与焦点。用同一夹具核对预览与实投，模拟缺配置、旧接口、并发、失败重试。确认零预置活动、试投统计不变、原公告与充值路径正常。每个工作区执行 `git diff --check`、`git status --short`，列实际结果、跳过项和原因。 |

仅在本机工具缺失时可用 corepack pnpm@9.15.9，确保构建子进程能找到 pnpm，Go 备份测试需要 Git 的 sh。不要将跳过视为通过。
