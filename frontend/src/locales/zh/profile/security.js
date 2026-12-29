export default {
    title: "安全",
    description: "管理密码、已关联的登录方式和 API 访问。",
    changePasswordHeading: "更改密码",
    setPasswordHeading: "设置密码",
    changePasswordDescription: "更改用于登录账户的密码。",
    setPasswordDescription: "为账户添加密码登录方式。",
    currentPassword: {
        title: "当前密码",
        description: "验证当前密码。",
        placeholder: "输入当前密码"
    },
    newPassword: {
        title: "新密码",
        description: "至少输入 6 个字符。",
        placeholder: "输入新密码"
    },
    confirmPassword: {
        title: "确认新密码",
        description: "再次输入新密码。",
        placeholder: "再次输入新密码"
    },
    cancel: "取消",
    changePasswordSubmit: "更改密码",
    setPasswordSubmit: "设置密码",
    deleteAccount: {
        heading: "删除账户",
        description: "永久删除您的账户及其中的所有数据。",
        button: "删除账户…",
        dialogTitle: "要删除您的账户吗？",
        warning: "此操作会删除您的位置历史、时间线、旅行、收藏、共享和设置，并在所有设备上退出登录。此操作无法撤销。如需保留数据，请先导出。",
        passwordLabel: "输入密码以确认",
        emailLabel: "输入 {email} 以确认",
        confirm: "删除我的账户",
        wrongPassword: "密码不正确。",
        failed: "无法删除账户。",
        done: {
            title: "账户已删除",
            detail: "您已退出登录。服务器正在删除您的数据。"
        }
    },
    validation: {
        currentRequired: "请输入当前密码",
        newRequired: "请输入新密码",
        newTooShort: "密码至少需要 6 个字符",
        confirmRequired: "请再次输入新密码",
        mismatch: "两次输入的密码不一致"
    }
}
