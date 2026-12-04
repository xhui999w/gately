# Gately 反代精简版

这是面向家庭服务器和 NAS 的构建。保留动态域名、Web 服务和 SSL 证书三个功能模块，以及管理登录、设置和日志。DDNS 支持 A 和 AAAA，Web 监听支持 IPv4、IPv6 和双栈。站点可经公网 IPv6 接入，再由 Gately 连到内网 IPv4 或 IPv6 后端。

## 从 Lucky 迁移

1. **动态域名**。在 DNS.HE 将现有的泛域名 AAAA 标为动态记录。在 Gately 选择 **Hurricane Electric (DNS.HE)**，填写该记录的 **DDNS Key**。例如区域填 `example.com`，主机记录填 `*.home`，类型为 `AAAA`，值为 `{ipv6Addr}`。IPv6 来源选择网卡或查询网址，确认结果是 **运行 Gately 的主机或容器实际可从外网访问的地址**。访问 IPv6 查询网址时，容器需要有可用的 IPv6 出站网络。同一个完整记录名的 A 和 AAAA 可以共用密钥。其他域名的密钥不同时分开建任务。
2. **SSL 证书**。继续让现有 acme.sh 任务以 DNS-01 续签泛域名证书。在 Gately 选择「文件」来源，填完整链和私钥的绝对路径。Docker 部署时将证书输出目录只读挂载到容器，例如 `/certs`，在界面填容器内路径。Gately 启动后会周期性重新读取文件，如需立即重读，在证书页面打开该证书并重新保存。如果原先由 Lucky 负责调度签发，先把 acme.sh 续签任务及证书安装路径迁到宿主机，再停用 Lucky。DNS.HE 记录的 DDNS Key 用于更新地址记录。用 Gately 内置 ACME 签发泛域名时，需使用支持 DNS-01 的 DNS 服务商。
3. **Web 服务**。建一个 HTTPS 监听，例如 TCP `1688`，网络选 IPv6，监听地址留空可跟随主机的动态 IPv6。每个子域名加一条反向代理，例如 `media.home.example.com → http://192.168.1.10:9096`、`files.home.example.com → http://192.168.1.10:32180`。默认站点保持停用，未匹配名称返回 404。公网访问地址是 `https://media.home.example.com:1688`。
4. **外网验证**。在路由器的 IPv6 入站规则中，仅放行到 Gately 的 TCP `1688`，同时确认宿主机防火墙允许该端口。管理端口 `16680` 保持在局域网或 VPN 内。先用不同的临时监听端口试跑，从支持 IPv6 的外部网络检查子域名的 AAAA、证书和站点响应。切换时停用 Lucky 上相同端口的监听和同一域名的 DDNS 任务，再让 Gately 接管。纯 IPv4 客户端需要可达的公网 IPv4/A 记录，或双栈中转入口。

相关文档：[DNS.HE 动态记录](https://dns.he.net/docs.html)、[Gately SSL 证书](https://gately.cn/docs/modules/ssl)、[acme.sh 的 DNS.HE 插件](https://github.com/acmesh-official/acme.sh/blob/master/dnsapi/dns_he.sh)。

## 构建

从本 fork 的 `ipv6-proxy-lite` 分支根目录执行。Go、Node.js 和 pnpm 的版本要求见 [CONTRIBUTING.md](../CONTRIBUTING.md)。默认语言为简体中文，可加 `-lang cjk-en` 保留简繁英。

以下示例版本使用分支基于的上游版本 v0.7.0。同步到新版本后，构建时更新版本号。

Linux 二进制包（选用与 NAS CPU 匹配的目标）：

```sh
go run ./tools/custombuild build -ipv6-proxy-lite -version v0.7.0 \
  -targets linux-amd64,linux-arm64 -out dist/ipv6-proxy-lite
```

Docker 镜像（在 Bash 中执行，需安装 `jq`）：

```bash
profile=$(go run ./tools/custombuild resolve -ipv6-proxy-lite -targets docker) || exit
mapfile -t build_args < <(jq -r '.dockerArgs[]' <<<"$profile")
args=()
for arg in "${build_args[@]}"; do args+=(--build-arg "$arg"); done
docker build "${args[@]}" --build-arg VERSION=v0.7.0 -t gately-ipv6-proxy-lite:local .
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
