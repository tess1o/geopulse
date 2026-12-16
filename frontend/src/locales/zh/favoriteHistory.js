export default {
    "preview": {
        "title": "将发生的变化",
        "added": "新增",
        "applies": "适用：{period}",
        "renamed": "由 {name} 改名",
        "placeChanged": "城市和国家：{before} → {after}",
        "moved": "移动了 {distance}",
        "reshaped": "区域形状已更改（虚线为原形状）",
        "shapeLabel": "更改前后的区域形状",
        "nowUsed": "现在用于{visits}",
        "noLongerUsed": "不再用于{visits}",
        "visitsAll": "所有到访",
        "visitsBefore": "{date} 之前的到访",
        "visitsFrom": "{date} 起的到访",
        "visitsBetween": "{from} 至 {until} 的到访"
    },
    "period": {
        "always": "不限日期",
        "from": "自 {date} 起",
        "until": "自 {date} 起停止使用",
        "between": "{from} 起，{until} 停止使用"
    },
    "statusName": {
        "ACTIVE": "当前有效",
        "PAST": "已结束",
        "SCHEDULED": "尚未生效"
    },
    "status": {
        "startsOn": "将于 {date} 生效",
        "since": "自 {date} 起",
        "replacedBy": "已于 {date} 由 {name} 接替",
        "willBeReplacedBy": "将于 {date} 由 {name} 接替",
        "endedOn": "已于 {date} 结束",
        "endsOn": "将于 {date} 结束"
    },
    "filter": {
        "label": "时段",
        "active": "当前有效",
        "all": "所有时段",
        "past": "已结束",
        "scheduled": "尚未生效",
        "counts": "{places} 个地点 · {versions} 个时段"
    },
    "table": {
        "versions": "{count} 个时段",
        "historyTooltip": "管理各时段的名称",
        "versionsLabel": "{name} 的时段"
    },
    "dateInput": {
        "timeLabel": "时间",
        "now": "此刻",
        "withTime": "指定时间",
        "skippedTime": "由于夏令时调整，{timezone} 中不存在此时间。请选择其他时间。",
        "atTime": "{when}（{timezone}）",
        "atMidnight": "此日期开始时的午夜（{timezone}）。",
        "timezone": "日期和时间使用 {timezone}",
        "stopsOn": "于 {date} 当天开始时停止使用；{date} 的到访使用其他名称。"
    },
    "card": {
        "title": "各时段的名称",
        "manage": "管理时段",
        "thisVersionNote": "此处的到访和统计属于 {name}，{period}。",
        "singleNote": "此地点保存了一个时段。"
    },
    "dialog": {
        "reviewChanges": "重新加载以供检查",
        "header": "{name} 的时段",
        "headerLoading": "各时段的名称",
        "intro": "每个时段有自己的详细信息。较早的访问保留当时生效的信息。",
        "gap": "{from} 至 {until} 之间没有适用的已保存名称。",
        "versionsLabel": "按日期排列的时段",
        "pending": "待应用更改",
        "queueNotice": "待处理更改通过收藏页的“全部应用”一起保存。“全部丢弃”会移除它们。",
        "queue": "添加到待处理更改",
        "queuedSummary": "更改已加入队列",
        "saved": "地点信息已保存。"
    },
    "actions": {
        "edit": "编辑",
        "correct": "修正详细信息",
        "split": "从指定日期更改",
        "period": "编辑日期",
        "resume": "从…再次使用",
        "delete": "移除…"
    },
    "fields": {
        "at": {
            "split": "更改生效时间",
            "resume": "重新生效时间"
        },
        "newName": "新名称",
        "latitude": "纬度",
        "longitude": "经度",
        "noStart": "无开始时间",
        "noEnd": "无结束时间"
    },
    "submit": {
        "split": "保存更改",
        "period": "保存日期",
        "resume": "再次使用",
        "delete": "移除"
    },
    "summary": {
        "split": "{date} 之前使用 {name}，之后使用 {newName}。",
        "resume": "{name} 自 {date} 起重新生效。",
        "period": "{name}：{period}。",
        "delete": "移除 {name}，不延长其他时段。",
        "rebuildFrom": "将在后台更新你从 {date} 起的时间线。",
        "rebuildAll": "将在后台更新你的整个时间线。",
        "removalRebuild": "将在后台更新你的时间线，包括你手动指定此名称的到访。"
    },
    "picker": {
        "visitOutsidePeriod": "此已保存名称不适用于此次到访的时间。",
        "outsidePeriod": "此收藏地点在到访时间无效，但仍会采用您的明确选择。"
    },
    "errors": {
        "generic": "无法保存地点信息。",
        "historyChanged": "此地点已在其他位置更改。您的编辑已保留。请检查更新后的预览，然后再次保存。",
        "reasons": {
            "START_NOT_BEFORE_END": "开始时间必须早于结束时间。",
            "DATE_OUTSIDE_VERSION": "请选择严格位于 {name} 所在时段内的时间。",
            "NO_PREVIOUS_VERSION": "没有紧邻的上一时段，请改为编辑日期。",
            "NOT_ENDED": "此名称尚无结束日期，请先设置何时停止使用。",
            "BEFORE_END": "此名称届时仍适用，请选择结束时或之后的日期。",
            "LATER_VERSION": "{otherName} 在此时或之后有效。请选择空档，或先更改或移除该时段。",
            "OVERLAP": "{name} 与 {otherName} 将同时适用，请调整时段。"
        },
        "load": "无法加载已保存的时段。"
    },
    "ux": {
        "preview": "预览",
        "removed": "已移除",
        "more": "更多",
        "back": "返回收藏",
        "cancelEdit": "取消本次编辑",
        "removePending": "从待处理项中移除",
        "editPending": "编辑待处理更改",
        "question": "发生了什么？",
        "correct": "信息有误",
        "correctHintAll": "{name} 的所有访问都将使用修正后的信息。",
        "correctHintFrom": "自 {date} 起对 {name} 的访问将使用修正后的信息。",
        "correctHintUntil": "{date} 之前对 {name} 的访问将使用修正后的信息。",
        "correctHintBetween": "{from} 至 {until} 期间对 {name} 的访问将使用修正后的信息。",
        "changed": "地点本身发生了变化",
        "changedHint": "例如名称、所有者或位置变了。所选日期之前的访问仍为 {name}；之后的访问使用新信息。",
        "allVisits": "{name} 的所有访问 — 修正详细信息",
        "visitAtStart": "此次访问从时段起点开始。请改为修正该时段的现有信息。",
        "visitOutside": "更改不能从此时段之外开始。请选择“仅此次访问”，或通过“管理时段 › 从指定日期更改”选择允许的日期。",
        "chooseDate": "请选择 {from} 和 {until} 之间的日期。",
        "saveFrom": "保存自 {date} 起的更改",
        "detailsPreview": "已关联到 {name} 的访问将获得修正后的信息。自定义访问名称保持不变。其他时段保持不变。",
        "geometryPreview": "此时段内的到访将匹配到新位置；时间线将在后台更新。",
        "changedPreview": "将在后台更新你从 {date} 起的时间线。",
        "validFrom": "开始",
        "validUntil": "停止使用",
        "endExclusive": "未指定时间时，将在所选日期开始时停止使用；当天的到访使用其他名称。",
        "takesOver": "接替 {name}",
        "handsOver": "由 {name} 接替",
        "moveEnd": "同时移动 {name} 的结束时间",
        "moveStart": "同时移动 {name} 的开始时间",
        "leaveGap": "在两者之间保留空档",
        "order": "开始时间必须早于结束时间。",
        "sharedClear": "{name} 在 {date} 共享此边界。请先更改或移除 {name}。",
        "emptyNeighbor": "{name} 将没有剩余时段；请改为移除它。",
        "datesRebuild": "将在后台更新你从 {date} 起的时间线。",
        "removeTitle": "移除 {name}（{period}）？",
        "removeBody": "此地点的其他时段保持不变。此时段内的访问将使用其他收藏或地址名称重新匹配。即使在这些日期之外，您手动分配给 {name} 的访问也可能受到影响。",
        "removeOnly": "仅移除此时段",
        "usePrevious": "这些日期改用 {name}",
        "singleDelete": "删除 {name}？其访问将使用其他收藏或地址名称重新匹配。",
        "structuralPending": "此地点已有待处理的日期或位置更改。请先应用或移除该更改，再添加其他更改。",
        "pendingRemoval": "此时段有待处理的移除操作。",
        "dropUpdate": "移除此时段之前，是否放弃待处理的信息更新？",
        "invalidTarget": "此时段已不存在。请移除此待处理项；无法应用它。",
        "reviewRequired": "应用更改前，请重新加载以供检查。",
        "discardEdit": "放弃此表单中未保存的更改？",
        "replacing": "要替换已保存的地点？",
        "replacingHint": "请编辑该收藏并选择“地点本身发生了变化”，使其停止生效。否则两者都可能生效，现有收藏可能仍会被使用。",
        "discardTitle": "放弃本次编辑？",
        "changedFrom": "更改起始时间",
        "periodNeedsRecreate": "您未编辑的日期已在其他位置更改。请移除此待处理日期编辑，并根据更新后的时段重新创建。",
        "beforeChange": "{date} 之前",
        "beforeChangeAny": "更改之前",
        "newDetails": "自 {date} 起：新信息",
        "newDetailsAny": "更改之后：新信息",
        "enterNewName": "请输入自 {date} 起使用的名称。",
        "keepName": "保留 {name}",
        "nothingChanged": "与 {name} 相同。请更改名称、城市、国家或位置。",
        "saveNamedFrom": "保存自 {date} 起的 {name}"
    }
}
