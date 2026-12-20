# gately-lite

这是面向家庭服务器和 NAS 的构建。保留动态域名、Web 服务和 SSL 证书三个功能模块，以及管理登录、设置和日志。DDNS 支持 A 和 AAAA，Web 监听支持 IPv4、IPv6 和双栈。站点可经公网 IPv6 接入，再由 Gately 连到内网 IPv4 或 IPv6 后端。

## 从 Lucky 迁移

1. **动态域名**。在 DNS.HE 将现有的泛域名 AAAA 标为动态记录。在 Gately 选择 **Hurricane Electric (DNS.HE)**，填写该记录的 **DDNS Key**。例如区域填 `example.com`，主机记录填 `*.home`，类型为 `AAAA`，值为 `{ipv6Addr}`。IPv6 来源选择网卡或查询网址，确认结果是 **运行 Gately 的主机或容器实际可从外网访问的地址**。访问 IPv6 查询网址时，容器需要有可用的 IPv6 出站网络。同一个完整记录名的 A 和 AAAA 可以共用密钥。其他域名的密钥不同时分开建任务。
2. **SSL 证书**。DNSHE 免费域名可在「SSL 证书」选择「ACME 自动申请」和「DNS-01」，服务商选「DNSHE 免费域名」。填写通配符域名、ACME 联系邮箱，以及在 DNSHE「免费域名 → API 管理」创建的 API Key 和 API Secret。Gately 自动添加和清理 TXT 验证记录，并按续签设置续期。已有外部证书也可以选择「文件」来源，将完整链和私钥目录只读挂载为 `/certs`。
3. **Web 服务**。建一个 HTTPS 监听，例如 TCP `1688`，网络选 IPv6，监听地址留空可跟随主机的动态 IPv6。每个子域名加一条反向代理，例如 `media.home.example.com → http://192.168.1.10:9096`、`files.home.example.com → http://192.168.1.10:32180`。默认站点保持停用，未匹配名称返回 404。公网访问地址是 `https://media.home.example.com:1688`。
4. **外网验证**。在路由器的 IPv6 入站规则中，仅放行到 Gately 的 TCP `1688`，同时确认宿主机防火墙允许该端口。管理端口 `16680` 保持在局域网或 VPN 内。先用不同的临时监听端口试跑，从支持 IPv6 的外部网络检查子域名的 AAAA、证书和站点响应。切换时停用 Lucky 上相同端口的监听和同一域名的 DDNS 任务，再让 Gately 接管。纯 IPv4 客户端需要可达的公网 IPv4/A 记录，或双栈中转入口。

相关文档：[DNS.HE 动态记录](https://dns.he.net/docs.html)、[Gately SSL 证书](https://gately.cn/docs/modules/ssl)、[DNSHE 免费域名 API](https://my.dnshe.com/knowledgebase/13/DNSHE-Free-Domain-API-User-Guide-V2.0.html?language=english)。

## 在绿联 NAS 部署

先准备项目目录，把与 NAS 架构匹配的精简版 Linux 可执行文件解压到其中并命名为 `gately`，在同目录创建 `data`。然后在 Docker 的「项目」中创建 `gately-lite`，选择该目录并导入 [Compose 配置](../deploy/gately-lite/docker-compose.yaml)。首次启动的管理入口绑定 `127.0.0.1:16680`，初始密码保存在数据目录的 `.initial-admin-password` 文件中。

已有精简版部署可以把 `GATELY_LITE_STORAGE` 设为原部署目录的绝对路径，沿用现有二进制和 `data`。如果使用文件来源的证书，把 `GATELY_LITE_FALLBACK_CERT_DIR` 设为证书目录的绝对路径。Compose 会从项目目录中的 `.env` 读取这两个路径。切换前停止使用同一个数据目录和监听端口的旧容器。

## 同步上游并更新精简版

在 Gately Lite 分支上合并上游的正式版本标签。首次配置 `git remote add upstream https://github.com/wangwanjie/gately.git`。在工作区干净时用 PowerShell 执行，版本号换成要同步的上游正式版本。

```powershell
./tools/update-gately-lite.ps1 -Version v0.7.8
```

脚本合并标签，检查 DNS 提供商和精简版模块，并生成 Linux amd64、arm64 两个压缩包。如果合并有冲突，解决冲突并完成合并后重新运行同一条命令。

绿联 NAS 使用与 CPU 架构匹配的压缩包。停止 Compose 项目并备份部署目录，用包里的 `gately` 替换现有二进制，沿用同目录的 `data` 和证书挂载，再重新创建容器。启动后在「关于」里确认版本并检查现有代理站点。

## 构建

从本 fork 的 `ipv6-proxy-lite` 分支根目录执行。Go、Node.js 和 pnpm 的版本要求见 [CONTRIBUTING.md](../CONTRIBUTING.md)。默认语言为简体中文，可加 `-lang cjk-en` 保留简繁英。

以下示例使用上游版本 v0.7.8。同步到新版本后，构建时更新版本号。

Linux 二进制包（选用与 NAS CPU 匹配的目标）：

```sh
go run ./tools/custombuild build -ipv6-proxy-lite -version v0.7.8 \
  -targets linux-amd64,linux-arm64 -out dist/ipv6-proxy-lite
```

Docker 镜像（在 Bash 中执行，需安装 `jq`）：

```bash
profile=$(go run ./tools/custombuild resolve -ipv6-proxy-lite -targets docker) || exit
mapfile -t build_args < <(jq -r '.dockerArgs[]' <<<"$profile")
args=()
for arg in "${build_args[@]}"; do args+=(--build-arg "$arg"); done
docker build "${args[@]}" --build-arg VERSION=v0.7.8 -t gately-ipv6-proxy-lite:local .
```

Linux Docker 可使用主机网络，使 Gately 使用宿主机的 IPv6 地址。下面让管理端仅绑定本机，通过 SSH 隧道可以打开管理页；HTTPS 监听在 Web 服务内配置。

```sh
docker run -d --name gately-ipv6-proxy-lite --restart unless-stopped \
  --network host \
  --mount "type=bind,src=/path/to/gately-data,dst=/etc/gately" \
  --mount "type=bind,src=/path/to/acme-output,dst=/certs,readonly" \
  gately-ipv6-proxy-lite:local -listen 127.0.0.1:16680
```

首次使用前创建配置目录，并按实际位置替换示例目录。升级时从本分支重新构建精简版，沿用原配置目录。
