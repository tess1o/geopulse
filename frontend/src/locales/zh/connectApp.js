/** Connecting the iPhone app (Chinese). */
export default {
    openApp: '在 GeoPulse 中打开',
    notInstalled: '还没有安装应用？',
    installGuide: '查看安装方法',
    done: '完成',
    newCode: '新二维码',
    tryAgain: '重试',
    failed: '无法连接应用，请重试。',
    demoDisabled: '演示模式下无法连接应用。',
    approved: '已允许，正在等待 iPhone…',
    completed: '已登录为 {email}。请在 GeoPulse 中完成设置。',
    denied: '连接已被拒绝。',
    expired: '此二维码已被使用或已过期。',
    card: {
        title: 'iPhone 版 GeoPulse',
        description: '将应用连接到此账户，无需输入服务器地址或密码。',
        button: '连接 iPhone',
        connected: 'iPhone 已连接 · 上次联系：{time}',
        connectedMany: '已连接 {count} 部 iPhone · 上次联系：{time}',
        waiting: 'iPhone 已连接 · 尚未发送位置。请在 iPhone 上的 GeoPulse 中开始记录。',
        silent: 'iPhone 已连接，但上次联系：{time}。请在 iPhone 上打开 GeoPulse 并检查是否已开启记录。',
        another: '连接另一部 iPhone',
        manage: '管理访问权限'
    },
    dialog: {
        title: '连接 iPhone'
    },
    phone: {
        description: '打开 GeoPulse 应用并将其连接到此账户。'
    },
    scan: {
        description: '使用 iPhone 相机扫描，或在 GeoPulse 中使用 Scan QR Code 扫描。',
        qrLabel: '用于连接 iPhone 应用的二维码',
        enterAddress: '输入地址以获取二维码。',
        addressLabel: '服务器地址',
        addressHint: 'iPhone 通过此地址访问 GeoPulse。',
        addressInvalid: '请输入类似 https://geopulse.example.com 的地址。',
        loopback: 'iPhone 无法访问此地址，它只在这台电脑上有效。请输入您在其他设备上打开 GeoPulse 时使用的地址。',
        unencrypted: '此地址未加密 (HTTP)。同一网络中的其他人可能会读取登录信息和您的数据。',
        copyLink: '复制设置链接',
        linkCopied: '设置链接已复制',
        copyFailed: '无法复制链接'
    },
    confirm: {
        question: '一部 iPhone 请求连接。它显示的是这个数字吗？',
        hint: '如果您的 iPhone 显示其他数字或没有显示数字，请选择“拒绝”。',
        allow: '允许',
        deny: '拒绝'
    },
    landing: {
        title: '连接 GeoPulse',
        description: '将 GeoPulse 应用连接到 {server}。',
        notIphone: '请在 iPhone 上打开此页面。',
        afterInstall: '安装后返回此页面，或重新扫描二维码。'
    },
    authorize: {
        title: '连接 GeoPulse',
        description: '以 {email} 的身份将 GeoPulse 应用连接到 {server}？',
        connect: '连接',
        cancel: '取消',
        notFromApp: '请从 GeoPulse 应用中打开此页面。'
    }
}
