# 部署官网到 Cloudflare Pages

本文只用于部署 `site/` 静态官网，不涉及桌面应用打包。
桌面版（Electron）的构建与分发方案另行设计。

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

打开终端输出的地址。重点检查首页截图、移动端导航、截图灯箱和复制按钮。

## 2. 用 Wrangler 部署

仓库根目录已经带 `wrangler.toml`，输出目录指向 `site`。

```bash
npx wrangler login
npx wrangler pages deploy
```

第一次部署会创建名为 `liteagent` 的 Pages 项目。
如果项目名已被占用，修改 `wrangler.toml` 里的 `name` 再执行。

想先看预览环境，加 `--branch preview`。
每次部署都会生成一个不可变预览地址，确认无误后再合入主分支。

## 3. 用 Git 集成部署

在 Cloudflare Dashboard 里：

1. 进入 Workers & Pages，选择 Create，再选 Pages。
2. 连接 GitHub 仓库 `Alphazer01214/my-go-lite-agent`。
3. 构建命令留空。
4. 构建输出目录填 `site`。
5. 根目录保持 `/`。

之后每次推送到 `main` 都会自动发布。

## 4. 绑定域名

在 Pages 项目的 Custom domains 里添加域名。
如果域名托管在 Cloudflare，DNS 会自动配置；否则按提示添加 CNAME。

绑定后修改 `site/index.html` 的社交卡片：

- 把 `og:image` 换成正式域名的绝对地址。
- 补一条 `og:url`。
- 需要搜索引擎收录时，再加 `sitemap.xml` 和 `robots.txt` 里的 Sitemap 行。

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

- 首页在 360px、768px、1440px 三档宽度下没有横向滚动。
- 三张截图都能打开灯箱，关闭后页面还能滚动。
- 复制按钮在 HTTP 和 HTTPS 下都能工作。
- GitHub、架构文档、插件目录链接都能打开。
- `site/404.html` 能通过不存在的路径访问到。
- OG 图片是绝对地址，且在无登录窗口里能访问。
