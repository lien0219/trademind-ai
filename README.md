<h1 align="center">贸灵 TradeMind</h1>

<p align="center">
  <strong>开源 AI 跨境电商增长与运营平台</strong>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue.svg"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white">
  <img alt="React" src="https://img.shields.io/badge/React-18+-61DAFB?logo=react&logoColor=111">
  <img alt="TypeScript" src="https://img.shields.io/badge/TypeScript-5+-3178C6?logo=typescript&logoColor=white">
  <img alt="Docker" src="https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white">
  <img alt="Self-hosted" src="https://img.shields.io/badge/Self--hosted-supported-2EA043">
</p>

<p align="center">
  简体中文 | <a href="README.en.md">English</a>
</p>

<p align="center">
  <a href="#快速开始">快速开始</a> ·
  <a href="#界面预览">界面预览</a> ·
  <a href="#核心能力">核心能力</a> ·
  <a href="#架构与技术栈">架构与技术栈</a> ·
  <a href="docs/README.md">文档中心</a>
</p>

<p align="center">
  <img src="docs/assets/img/readme-hero-zh.png" alt="TradeMind 产品预览" width="100%" />
</p>

TradeMind 是面向跨境卖家、品牌团队与开发者的开源 AI 运营平台，将商品采集、信息整理、内容生成、图片处理、草稿协同、平台刊登、订单与库存协同串成可观测的工作流，并提供可私有化部署、可审计、可二次开发的扩展底座。

## 为什么选择 TradeMind

| 方向 | TradeMind 的做法 |
| --- | --- |
| AI 商品增长 | 将商品采集、草稿管理、AI 标题与描述、图片处理和发布前检查汇聚到同一个运营空间。 |
| 多平台协同 | 店铺授权、订单同步、SKU 匹配、库存镜像与商品刊登围绕统一商品资产协同运转。 |
| 开放与可控 | Provider 架构覆盖 AI、存储、图片、平台和采集器；权限、审计与人工确认守住关键动作。 |
| 多企业协同 | 共享身份加入多个企业租户，按租户隔离角色、店铺授权和业务上下文；通过平台控制面开通并支持成员邀请、会话切换与租户生命周期管理。 |

## 界面预览

下面的界面预览展示 TradeMind 的核心工作流：**商品采集 → 商品草稿 → AI 内容优化**。从发现商品开始，到准备好可发布内容，每一步都清晰可追踪。

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/assets/img/2.png" alt="采集中心" width="100%" />
      <br />
      <sub><strong>采集中心</strong>：采集器入口与批量采集</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/assets/img/3.png" alt="采集任务" width="100%" />
      <br />
      <sub><strong>采集任务</strong>：链接提交、状态追踪与草稿关联</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="docs/assets/img/4.png" alt="采集监控" width="100%" />
      <br />
      <sub><strong>采集监控</strong>：Worker、任务与批次状态分布</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/assets/img/1.png" alt="AI 描述生成" width="100%" />
      <br />
      <sub><strong>AI 描述生成</strong>：生成卖点、规格与描述并应用到草稿</sub>
    </td>
  </tr>
</table>

## 核心能力

### AI 商品运营

- 商品采集：支持 1688、拼多多、淘宝/天猫与自定义规则采集。
- 商品草稿：统一管理商品、SKU、图片、库存阈值、采集告警与发布前检查。
- AI 内容：支持标题优化、描述生成、Prompt 模板、结果对比、人工应用与撤销。
- AI 图片：支持 remove.bg、OpenAI Image、ComfyUI 等 Provider，并通过异步任务队列执行。

### 多平台业务协同

- 店铺授权：支持 Douyin Shop OAuth、敏感配置加密与连接测试。
- 企业租户：支持平台受控开通、成员邀请与多租户身份、按租户 RBAC 和店铺授权、服务端会话切换及暂停撤权；迁移与生产验收边界见[多租户文档](docs/MULTI_TENANT_ARCHITECTURE.md)。
- 企业业务配置：按企业管理语言、时区、报表货币、采集规则、库存阈值、业务通知与品牌信息；支持配置模板、版本历史、预览导入及导出。
- 账号与邮件：提供开放注册、邀请注册和关闭注册策略，支持邮箱验证码、密码重置、SMTP 配置，以及分类邮件模板的编辑、预览与多语言内容。
- 多语言界面：管理端支持简体中文、英语、日语、繁体中文、韩语、泰语，企业与个人可分别配置语言偏好。
- 订单协同：支持订单同步、SKU 匹配、异常工作台等基础能力。
- 库存协同：支持库存镜像、预警与平台同步任务。
- ERP 采购与退货：提供仓库、供应商采购信息、补货建议人工确认创建采购草稿、采购单审批、分批收货、原收货关联退货、仓库库存流水与幂等保护，并提供审批/执行分权和版本冲突保护的管理端工作台。
- 库存周转与补货参考：按仓库和规格查看近 7、30 或 90 天的订单出库、数量周转、可用库存覆盖与交期缺口；库存记录不足时不推算，采购数量仍须人工确认。
- 从侧栏一级导航[仪表盘](docs/DASHBOARD_OVERVIEW_DESIGN.md#仪表盘)查看商品状态、AI 文案覆盖率、刊登任务、库存预警和运营待办。有订单利润权限时，可选快捷周期或自定义起止日期，按平台、店铺和原币查看订单趋势、收入与利润、费用构成和排行。
- 从侧栏一级导航「运营总览」进入[运营待办](docs/api.md#首页经营日报周报与运营待办)，按业务类型和优先级筛选，定位原单。部分店铺数据缺失时保留告警，可单独重试相应来源。
- 财务 → 经营现金流：按币种查看已登记的实际回款和采购付款，追溯冲正，比较回款周期与到期付款压力。管理员可手动保存未来收支预测，期满后对照实际凭据。见[核算口径](docs/api.md#经营现金流)。
- 财务 → 销售应收：按平台、店铺和币种核对结算、退款和已收凭据，追踪分次回款、账龄与逾期。管理员可对照采购应付查看未来收支差额，不发起资金交易。见[核算口径](docs/api.md#销售应收与资金预测)。
- 财务 → 采购应付：按供应商、收货仓和币种核对未付与多付金额，查看即将到期和已逾期的款项、账龄及有效付款记录。可从运营待办直达异常采购单。到期明细仅供查看，不会发起支付。
- 采购应付与供应商对账：按实际收货和已完成退货核对货款，人工确认期初已付金额、登记分次付款或冲正，分币种查看未付、多付与逾期。未确认历史单不算欠款，不发起资金交易。
- 采购跟单与供应商表现：从补货建议追溯待收采购单，按仓库、供应商和等待天数跟单；分币种查看收齐用时、退货率与规格采购价变化。
- 履约分仓与仓内作业：按整单 SKU 可用库存提供单仓候选，人工确认时原子绑定订单仓库并预占库存；同仓订单可进入持久化拣货波次，依次完成拣货/缺货登记、订单与商品条码及面单扫描复核、本地运费模板试算与人工确认、称重和明确出库，部分失败留待人工处理且不自动重试。
- 销售售后：支持订单明细级仅退款与退货退款草稿、审批、原订单仓收货、良品/残次品处置、累计超退保护和职责分离；售后完成后通过独立退款执行单人工登记外部资金结果或按平台只读事实确认，仍不调用支付或真实平台写接口。
- [经营利润分析](docs/api.md#经营利润分析) 按店铺、平台、商品和 SKU 分币种核算，识别亏损商品与低毛利订单，支持从汇总追溯到订单费用。经营看板显示核算完整度及费用趋势；支持人工确认的跨商品费用试算和本地异常诊断。试算与已核实金额隔离。库存健康按仓库识别滞销及高覆盖库存。
- 平台结算、仓库操作费、广告费用归属与订单预估利润：支持租户/店铺范围内的本地结算和广告费用 CSV 零写入预览、明确确认及不可变事实导入；按仓库维护版本化出库、拣货和打包费率，对已完成且通过打包扫描复核的订单人工确认费用快照；广告费用按店铺当地日确定性归属到已支付且未取消的订单，更正只追加调整或一次性冲正。订单预估利润 V6 优先使用覆盖全部包裹的同币种承运商实账，仅计入对账一致的平台费、结构有效的仓库操作费，以及明确声明未被结算覆盖的已确认广告归属，历史缺口和覆盖未知费用不补零，所有费用均是运营估算事实而非会计实际成本。
- 商品刊登：支持多平台刊登中心、单商品与批量草稿创建、批量发布流程、AI 标题/描述复核、AI 图片处理、草稿映射、发布任务、失败恢复与人工校正。
- AI 客服：支持建议回复与人工确认外发；可按店铺显式开启低风险自动回复，默认关闭并保留频率、订单上下文、敏感承诺、审计与人工接管保护。

### 工程化与扩展

- Provider 架构：AI、存储、图片、平台、采集能力均通过 Provider 抽象扩展。
- 自部署友好：默认 PostgreSQL + Redis，支持本地开发和 Docker Compose 完整部署。
- Monorepo 协作：backend、admin、collector 与文档规则统一维护，适合团队协作与持续演进。
- 可靠性地基：关键写路径统一幂等，AI 结果应用/撤销保护，Webhook 快速 ACK，异步 Worker 租约防止陈旧写回。

## 架构与技术栈

| 层级 | 技术栈 |
| --- | --- |
| Backend | Go + Gin + GORM |
| Admin | React + TypeScript + Ant Design Pro |
| Collector | Node.js + TypeScript + Playwright |
| Data | PostgreSQL + Redis |
| Deploy | pnpm workspace + Docker Compose |
| Extension Points | AI / Storage / Image / Platform / Collector Providers |

## TradeMind MCP

在「企业工作台 → MCP 服务」按客户端授权商品、订单、库存、补货和经营查询。草稿及任务请求由本人在后台确认；服务和额外任务入口默认关闭。支持 `/api/mcp` Streamable HTTP；仅支持 stdio 的本地客户端可在 `backend` 目录构建 `go build -o mcp-stdio ./cmd/mcpstdio`。详见 [MCP 接入与权限](docs/mcp.md)。

## 快速开始

### 本地开发

```bash
pnpm install
pnpm install:collector:browsers
pnpm dev
```

常用命令：

```bash
pnpm check:dev
pnpm dev:infra
pnpm dev:backend
pnpm dev:admin
pnpm dev:collector
pnpm build:admin
pnpm build:collector
pnpm seed:demo-data
pnpm seed:demo-permissions
```

开发环境默认连接隔离的 PostgreSQL 与 Redis 7；本机服务版本要求见 [本地开发说明](docs/development.md)。完整自动化回归由 GitHub Actions 持续执行。

### Docker 部署

以下复制命令仅用于首次安装，升级时保留原有 `.env`。空库首次启动先填 `ADMIN_BOOTSTRAP_EMAIL` 或 `ADMIN_BOOTSTRAP_PHONE`，并设置 `ADMIN_BOOTSTRAP_PASSWORD`。会话有效期、登录锁定、批量上限、并发、超时、重试、心跳与回收、上传、Webhook 请求体上限、告警冷却和抖店库存读取参数可在「设置 → 系统设置 → 运行参数」维护。清空后保存可恢复部署默认值，生效时间见[配置说明](docs/env.md#运行参数)。[系统告警恢复通知](docs/env.md#系统告警恢复通知)在「站点与告警」中设置，下次恢复时生效。

```bash
cp .env.example .env
# 在 .env 中设置独立随机的 COLLECTOR_SERVICE_TOKEN（至少 32 字符）
docker compose -f docker-compose.full.yml up -d --build
```

Windows PowerShell：

```powershell
Copy-Item .env.example .env
# 在 .env 中设置独立随机的 COLLECTOR_SERVICE_TOKEN（至少 32 字符）
docker compose -f docker-compose.full.yml up -d --build
```

GitHub Actions 将 backend、admin 和 collector 发布到统一的 GHCR Package `ghcr.io/lien0219/trademind`。完整 Compose 仍支持本地构建；使用预构建镜像时：

```bash
# 在 .env 中设置 COLLECTOR_SERVICE_TOKEN，并覆盖以下镜像引用
TRADEMIND_BACKEND_IMAGE=ghcr.io/lien0219/trademind:backend-main
TRADEMIND_ADMIN_IMAGE=ghcr.io/lien0219/trademind:admin-main
TRADEMIND_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind:collector-main
docker compose -f docker-compose.full.yml pull backend admin collector
docker compose -f docker-compose.full.yml up -d --no-build
```

只有 `main` 上尚未发布的 `deploy/IMAGE_VERSION` 才会触发镜像发布。三个服务的临时 OCI 镜像全部通过质量、双架构、来源和安全检查后，才写入不可变的 `<service>-main-v<version>`。`<service>-sha-<full-commit>` 和 `<service>-main` 是正式镜像的别名，普通提交不再移动 `main` 标签。正式部署使用 Release 清单中的 `image@sha256:<manifest-digest>`。详见 [Docker 部署](docs/docker-deployment.md#正式发布)。

管理端侧栏底部显示当前构建版本。点击右侧的“检查更新”可查看 GitHub 最新正式版，不会自动升级。

生产环境使用只拉取预构建镜像的 Compose：

```bash
cp .env.example .env
# 在 .env 中设置生产密钥和 Release 清单中的三个 image@sha256 引用
docker compose -f deploy/production/compose.yml pull
docker compose -f deploy/production/compose.yml up -d
```

默认访问地址：

| 服务 | 地址 |
| --- | --- |
| Admin | <http://127.0.0.1:8000> |
| Backend Health | <http://127.0.0.1:8080/health> |

完整 Compose 中 Collector 仅供 backend 通过内部网络访问，不发布宿主机端口；PostgreSQL 与 Redis 仅绑定宿主机回环地址。平台连接默认采用安全的审核式草稿流程：非抖店链路先生成本地刊登草稿，抖店动作经过权限与运营任务审核后写入平台草稿。

Admin 根路径展示公开产品首页，访客可从首页进入登录页或注册页；登录后再进入运营工作台。

更多说明：

- [本地开发](docs/development.md)
- [Docker 部署](docs/docker-deployment.md)
- [环境变量](docs/env.md)

## 文档导航

- [docs/README.md](docs/README.md)：完整文档入口。
- [docs/development.md](docs/development.md)：本地开发、调试与常用命令。
- [docs/docker-deployment.md](docs/docker-deployment.md)：Docker Compose 完整部署与运维说明。
- [docs/api.md](docs/api.md)：API 契约、统一返回与鉴权说明。
- [docs/provider.md](docs/provider.md)：Provider 扩展机制与安全约束。
- [docs/architecture.md](docs/architecture.md)：系统架构、分层与数据流说明。
- [docs/branching.md](docs/branching.md)：分支策略与 PR 规则。

## 贡献与社区

- 贡献代码或文档前，请先阅读 [CONTRIBUTING.md](CONTRIBUTING.md)。
- 安全问题请参考 [SECURITY.md](SECURITY.md)。
- 如果你愿意补充更好的截图、示例数据或文档，也非常欢迎提交 PR。
- 赞助方式见 [docs/sponsor.md](docs/sponsor.md)。

## License

本项目基于 [Apache License 2.0](LICENSE) 开源。
