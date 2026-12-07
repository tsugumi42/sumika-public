# 线上字节对拍的登记

`.body` 是假网关收到的整份请求体，原样字节。改了场景、改了请求体字节，先在下面登记原因，再用 `WIRE_UPDATE=1` 重录；没登记的不写。
格式：`- <场景>：原因`。

- plain-text：首次录制（2026-11-16，P2-6 第 1 步）
- tool-call：首次录制（2026-11-16，P2-6 第 1 步）
- tool-image：首次录制（2026-11-16，P2-6 第 1 步）
- thinking-content：首次录制（2026-11-16，P2-6 第 1 步）
- thinking-details：首次录制（2026-11-16，P2-6 第 1 步）
- assistant-null：首次录制（2026-11-16，P2-6 第 1 步）
- unclosed-call：首次录制（2026-11-16，P2-6 第 1 步）
- stopped-skip：首次录制（2026-11-16，P2-6 第 1 步）
- subtask：首次录制（2026-11-16，P2-6 第 1 步）
- compact：首次录制（2026-11-16，P2-6 第 1 步）
- compact：压缩提示词的回归例子改成通用说法（公开前清理），不再写具体饮食偏好（2026-11-17）
- plain-text：移除编码代理内置工具声明（仅保留 clipboard/open/notify）（2026-12-07）
- tool-call：移除编码代理内置工具声明（仅保留 clipboard/open/notify）（2026-12-07）
- tool-image：移除编码代理内置工具声明（仅保留 clipboard/open/notify）（2026-12-07）
- thinking-content：移除编码代理内置工具声明（仅保留 clipboard/open/notify）（2026-12-07）
- thinking-details：移除编码代理内置工具声明（仅保留 clipboard/open/notify）（2026-12-07）
- compact：移除编码代理内置工具声明（仅保留 clipboard/open/notify）（2026-12-07）
