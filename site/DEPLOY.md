# 部署官网到 Cloudflare Pages

本文只用于部署 `site/` 静态官网，不涉及桌面应用打包。
英文页面位于站点根目录，简体中文页面位于 `zh-CN/`。两种语言共用脚本、样式与静态资源。

`site/` 是纯静态站，没有构建步骤、没有外部依赖、没有后端。
Cloudflare Pages 可以直接托管，免费额度足够。

## 1. 本地预览

任选一种：

```bash
npx serve site
```

```bash
python -m http.server 8080 --directory site
```

打开终端输出的地址。重点检查首页截图、移动端导航、截图灯箱和复制按钮。测试视频章节跳转时请使用支持 HTTP Range 的静态服务器。

## 2. 用 Wrangler 部署

在仓库根目录执行以下命令，指定实际的 Pages 项目名称。

```bash
npx wrangler login
npx wrangler pages deploy site --project-name lite-harness
```

如尚未创建项目，请先在 Pages 中创建并核对目标项目名。

想先看预览环境，加 `--branch preview`。
每次部署都会生成一个不可变预览地址，确认无误后再合入主分支。

## 3. 用 Git 集成部署

在 Cloudflare Dashboard 里：

1. 进入 Workers & Pages，选择 Create，再选 Pages。
2. 连接 GitHub 仓库 `Alphazer01214/lite-harness`。
3. 构建命令留空。
4. 构建输出目录填 `site`。
5. 根目录保持 `/`。

之后每次推送到 `main` 都会自动发布。

## 4. 绑定域名

在 Pages 项目的 Custom domains 里添加域名。
如果域名托管在 Cloudflare，DNS 会自动配置；否则按提示添加 CNAME。

当前页面使用 GitHub About 中的 `https://liteharness.alphazer01214.top/`。域名变化时，同步修改两种语言页面中的 canonical、hreflang、og:url、og:image，以及两份 README、sitemap.xml 和 robots.txt 中的绝对地址。

## 5. 检查缓存与安全头

`site/_headers` 会被 Pages 自动应用。部署后可以检查：

```bash
curl -I https://你的域名/
curl -I https://你的域名/assets/logo-l-core.svg
```

应该能看到 CSP、`X-Content-Type-Options` 和静态资源的长期缓存。
`/assets/*` 使用一年缓存，所以换图时请改文件名，不要覆盖旧文件。

## 6. 回滚

Pages 保留每次部署。Dashboard 的 Deployments 页面可以一键回滚到任意历史版本。

## 发布前清单

- 中英文首页、案例、架构和代码地图在 360px、768px、1440px 三档宽度下没有横向滚动。
- 语言链接可切换到同一页面的另一种语言。代码地图可圈选、预览、复制和重置。
- 三张截图都能打开灯箱，关闭后页面还能滚动。
- 复制按钮在 HTTP 和 HTTPS 下都能工作。
- GitHub、架构文档、插件目录链接都能打开。
- `site/404.html` 能通过不存在的路径访问到。
- OG 图片是绝对地址，且在无登录窗口里能访问。
