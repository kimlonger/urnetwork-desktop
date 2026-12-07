# URnetwork 桌面代理

面向 Windows 10/11 x64 的便携代理客户端，使用 URnetwork SDK 连接出口。支持国家选择、速度优先模式、上传和下载速率、网站和地址网段分流。只监听本机，运行时禁用流量共享和贡献中继。

## 使用

当前源码为 v0.6.8 测试版，可从 [v0.6.8 测试版发布页](https://github.com/kimlonger/urnetwork-desktop/releases/tag/v0.6.8)下载 Windows x64 版 EXE，或按下方说明从源码构建。已有访客身份和分流设置会继续使用，具体用法见[使用说明](README-Start.md)。

住宅类型与速度取决于实际出口；本版本提供检测功能，但不保证住宅 IP 或与 URnetwork 桌面 VPN 相同的速度。若 Windows 已启用其他系统代理，程序默认不接管系统代理。

## 构建

需要 Go 1.26 或更新版本，以及包含 `windres` 的 MinGW-w64 工具链。将两者加入 PATH 后，在 Windows x64 上运行：

```powershell
.\build.ps1
```

脚本校验固定版本的 SDK，生成图标资源，运行自动测试，并将单文件 EXE 输出到 `dist`。

## 开源许可证

本项目的原创代码、文档和应用图标采用 [MIT 许可证](LICENSE)，也适用于 v0.6.2 中发布的原创内容。随附的 SDK、依赖和规则数据各自沿用原有许可证。

## 第三方组件

- 本仓库附带 URnetwork 官方 Windows SDK `2026.12.6-1117866130` 的原版 x64 DLL。SDK 及其依赖的许可见 [SDK-Licenses.json](SDK-Licenses.json)，对应源码版本为 [SDK](https://github.com/urnetwork/sdk/tree/6d13918c02a5c84a9aecf7fc03f66dc239607257) 和 [Connect](https://github.com/urnetwork/connect/tree/69863b478fabddf2470112ffd83d0773431462c0)。官方 SDK 下载见[上游发布页](https://github.com/urnetwork/build/releases/tag/v2026.12.6-1117866130)。
- 国内域名和网段从 [MetaCubeX 规则库](https://github.com/MetaCubeX/meta-rules-dat) 提取为可编辑的 `cn-domain.list` 和 `cn-ip.list`，随附[规则数据许可](CN-rule-lists-LICENSE.txt)。
