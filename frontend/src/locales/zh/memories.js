/**
 * Memories (Chinese). See en/memories.js.
 */
export default {
    page: {
        title: "回忆",
        headline: "往年的这一周",
        weekOf: "{date} 这一周",
        summary: "{years} 年间的 {count} 条回忆",
        previousWeek: "上一周",
        nextWeek: "下一周",
        chooseWeek: "选择一周",
        chooseWeekTitle: "前往某一周",
        chooseWeekText: "选择任意一天：回忆会显示它所在的一周，从之前的周日开始。",
        thisWeek: "本周",
        hiddenList: "已隐藏的回忆",
        getWeekly: "每周日接收",
        loading: "正在回顾…"
    },
    empty: {
        noHistoryTitle: "回忆需要已记录的历史",
        noHistoryText: "导入位置历史或开始记录后，过去的时光会出现在这里。",
        importData: "导入数据",
        setUpTracking: "设置记录",
        firstYearTitle: "你的第一批回忆将在 {date} 出现",
        firstYearText: "回忆至少回顾一年前的时光。在此之前，可以在时间线和回顾中查看已记录的内容。",
        openTimeline: "打开时间线",
        openRewind: "打开回顾",
        quietTitle: "往年的这一周没有任何记录",
        quietText: "下一期将在 {date} 推出。",
        allHiddenTitle: "本周的回忆都被你的隐藏规则过滤掉了",
        allHiddenText: "你可以随时取消隐藏。",
        manageHidden: "管理已隐藏的回忆"
    },
    error: {
        title: "无法加载回忆",
        retry: "重试"
    },
    card: {
        kinds: {
            JOURNEY: "旅程",
            LONG_TRIP: "长途出行",
            CITY_VISIT: "城市造访",
            PLACE_VISIT: "到访",
            NOTE: "笔记",
            NAMED_TRIP: "行程",
            LABEL: "标签",
            FIRST_COUNTRY: "首次记录的到访",
            FIRST_CITY: "首次记录的到访",
            PLACE: "重新发现",
            WEEK: "一周"
        },
        onThisDay: "{count} 年前的今天",
        thisWeek: "{count} 年前的这一周",
        yearsAgo: "{count} 年前",
        earlier: "早 {count} 年",
        weekAgo: "{count} 年前你的这一周",
        weekEarlier: "早 {count} 年时你的这一周",
        story: {
            nightsAway: "你在外度过了 {count} 晚。",
            atLeastNightsAway: "你在外度过了至少 {count} 晚。",
            dayOut: "一日往返，当天回到家。",
            travel: "记录了 {distance} 的行程。",
            travelBy: "记录了 {distance} 的行程，主要{mode}。",
            fromHome: "距家 {distance}。",
            hoursHere: "你在这里待了 {count} 小时。",
            minutesHere: "你在这里待了 {count} 分钟。",
            longTrip: "一次 {distance} 的出行。",
            longTripBy: "一次 {distance} 的出行，{mode}。",
            firstCountry: "你在这个国家的第一个记录日。",
            firstCity: "你在这座城市的第一个记录日。",
            started: "开始于 {date}。",
            rediscover: "你在 {from} 到 {to} 之间来过这里 {count} 天。",
            noVisitSince: "此后没有记录到访。",
            weekPlaces: "你去了 {count} 个地方。",
            weekAtHome: "除了家，没有记录其他地点。",
            weekLongestHours: "除了常去的地方，停留最久的是 {place}（{day}），{count} 小时。",
            weekLongestMinutes: "除了常去的地方，停留最久的是 {place}（{day}），{count} 分钟。",
            weekFarthest: "离家最远 {distance}。"
        },
        modes: {
            WALK: "步行",
            RUNNING: "跑步",
            BICYCLE: "骑自行车",
            CAR: "开车",
            MOTORCYCLE: "骑摩托车",
            PUBLIC_TRANSPORT: "乘公共交通",
            TRAIN: "乘火车",
            FLIGHT: "乘飞机",
            BOAT: "乘船"
        },
        firstCountry: "首次记录到访{name}",
        firstCity: "首次记录到访{name}",
        home: "家",
        flag: "{country}国旗",
        zone: "当地日期（{zone}）",
        zoneFallback: "日期使用你的个人资料时区 {zone}；当地时区未知",
        actions: {
            openDays: "打开这几天",
            openDay: "打开这一天",
            openTrip: "打开行程",
            openLabel: "打开标签",
            viewVisits: "查看到访",
            more: "{headline} 的更多选项"
        },
        photosFailed: "无法加载照片",
        seeAllPhotos: "查看全部 {count} 张照片",
        seeManyPhotos: "查看全部照片（{count}+）",
        retryPhotos: "重试",
        photoAlt: "{headline} 的照片"
    },
    hide: {
        memory: "隐藏这条回忆",
        place: "不再显示来自{label}的回忆",
        dates: "隐藏这些日期的回忆…",
        hidden: "回忆已隐藏。",
        undo: "撤销",
        failed: "无法隐藏这条回忆",
        datesTitle: "隐藏这些日期的回忆",
        datesText: "与这些日期重叠的回忆将不会显示。不会删除任何内容。",
        datesConfirm: "隐藏",
        cancel: "取消"
    },
    hiddenList: {
        title: "已隐藏的回忆",
        description: "符合这些规则的回忆不会显示。取消隐藏后会重新出现；没有删除任何内容。",
        empty: "你还没有隐藏任何回忆。",
        unhide: "取消隐藏",
        failed: "无法移除该规则",
        close: "关闭",
        kinds: {
            MEMORY: "回忆",
            EVENT: "回忆",
            PLACE: "地点",
            CITY: "城市",
            COUNTRY: "国家",
            DATES: "日期"
        }
    }
}
