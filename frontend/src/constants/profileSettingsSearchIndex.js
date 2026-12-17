export const PROFILE_SETTINGS_SEARCH_INDEX = [
  {
    id: 'fullName',
    title: 'Full Name',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['name', 'display name', 'user name']
  },
  {
    id: 'language',
    title: 'Language',
    // Resolved through the catalogs by buildProfileSettingsIndex, which reads `titleKey` when present.
    // Keywords stay bilingual so the setting is findable whichever language the UI is in.
    titleKey: 'settings.language.title',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['language', 'locale', 'translation', 'english', 'ukrainian', 'мова', 'українська', 'переклад']
  },
  {
    id: 'timezone',
    title: 'Timezone',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['time zone', 'tz', 'offset']
  },
  {
    id: 'dateFormat',
    title: 'Date Format',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['date', 'format', 'dmy', 'mdy', 'ymd']
  },
  {
    id: 'timeFormat',
    title: 'Time Format',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['time', 'format', '12h', '24h']
  },
  {
    id: 'timeDisplayMode',
    title: 'Timeline Time Zone',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['time', 'timezone', 'time zone', 'local time', 'travel', 'location']
  },
  {
    id: 'distanceUnit',
    title: 'Distance Unit',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['distance', 'speed', 'metric', 'imperial', 'units']
  },
  {
    id: 'temperatureUnit',
    title: 'Temperature Unit',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['temperature', 'weather', 'celsius', 'fahrenheit', 'units']
  },
  {
    id: 'defaultRedirectUrl',
    title: 'Default Home Page',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['redirect', 'landing page', 'home', 'default page']
  },
  {
    id: 'customRedirectUrl',
    title: 'Custom Redirect URL',
    tab: 'profile',
    subtitle: 'Profile',
    keywords: ['custom redirect', 'custom url', 'landing url'],
    visibilityHint: 'Set "Default Home Page" to "Custom URL..." to edit this setting.'
  },

  {
    id: 'currentPassword',
    title: 'Current Password',
    tab: 'security',
    subtitle: 'Security',
    keywords: ['password', 'security']
  },
  {
    id: 'newPassword',
    title: 'New Password',
    tab: 'security',
    subtitle: 'Security',
    keywords: ['password', 'security', 'change password']
  },

  {
    id: 'mapRenderMode',
    title: 'Map Render Mode',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['map', 'render', 'vector', 'raster']
  },
  {
    id: 'customMapTileUrl',
    title: 'Custom Raster Tile URL',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['tiles', 'map tiles', 'raster', 'osm']
  },
  {
    id: 'customMapStyleUrl',
    title: 'Custom Vector Style URL',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['style', 'map style', 'vector', 'maplibre']
  },
  {
    id: 'defaultDateRangePreset',
    title: 'Default Date Range Preset',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['default date range', 'today', 'yesterday', 'last week', 'last month']
  },
  {
    id: 'showUnknownActivity',
    title: 'Show Unknown Activity',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['unknown activity', 'gaps', 'empty days', 'hide', 'sparse imports']
  },
  {
    id: 'showCurrentLocationTelemetry',
    title: 'Show Telemetry In Current Location Popup',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['telemetry', 'current location', 'popup']
  },
  {
    id: 'enable3dBuildingsByDefault',
    title: 'Enable 3D Buildings by Default',
    tab: 'timelineDisplay',
    subtitle: 'Map display',
    keywords: ['3d', 'buildings', 'maptiler', 'vector map']
  },
  {
    id: 'pathSimplificationEnabled',
    title: 'Enable Path Simplification',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['path simplification', 'gps path', 'map performance']
  },
  {
    id: 'pathSimplificationTolerance',
    title: 'Simplification Tolerance',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['tolerance', 'path simplification', 'meters'],
    visibilityHint: 'Enable "Path Simplification" to edit this setting.'
  },
  {
    id: 'pathMaxPoints',
    title: 'Maximum Points',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['max points', 'path limit', 'performance'],
    visibilityHint: 'Enable "Path Simplification" to edit this setting.'
  },
  {
    id: 'pathAdaptiveSimplification',
    title: 'Adaptive Simplification',
    tab: 'timelineDisplay',
    subtitle: 'Display',
    keywords: ['adaptive', 'path simplification', 'auto'],
    visibilityHint: 'Enable "Path Simplification" to edit this setting.'
  },
  {
    id: 'colorScheme',
    title: 'Color Vision Preset',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['color blind', 'colorblind', 'color vision', 'daltonism', 'deuteranopia', 'protanopia', 'tritanopia', 'high contrast', 'accessibility', 'palette']
  },
  {
    id: 'defaultPathColor',
    title: 'Path Color',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['path color', 'default color', 'trip line', 'appearance']
  },
  {
    id: 'activePathColor',
    title: 'Selected Trip Color',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['path color', 'highlighted', 'active', 'colorblind', 'color blind', 'accessibility', 'red', 'yellow']
  },
  {
    id: 'pathWidth',
    title: 'Line Width',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['line width', 'thickness', 'thick', 'path width', 'visibility', 'accessibility']
  },
  {
    id: 'pathOutlineEnabled',
    title: 'Line Outline',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['outline', 'border', 'halo', 'contrast', 'satellite', 'visibility', 'accessibility']
  },
  {
    id: 'showMapScale',
    title: 'Scale Bar',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['scale', 'scale bar', 'ruler', 'distance', 'km', 'miles', 'map']
  },
  {
    id: 'speedBandPalette',
    title: 'Driving Speed Colors',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['speed', 'speed colors', 'car', 'driving', 'red green', 'colorblind', 'color blind', 'deuteranopia', 'protanopia', 'satellite']
  },
  {
    id: 'pathColorMode',
    title: 'Color Paths by Day',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['day', 'days', 'per day', 'multi-day', 'week', 'trip', 'vacation', 'path color', 'route color']
  },
  {
    id: 'dayPalette',
    title: 'Day Colors',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['day colors', 'palette', 'okabe-ito', 'colorblind', 'color blind', 'multi-day']
  },
  {
    id: 'heatmapGradient',
    title: 'Heatmap Colors',
    tab: 'appearance',
    subtitle: 'Appearance',
    keywords: ['heatmap', 'gradient', 'viridis', 'cividis', 'colorblind', 'color blind']
  },

  {
    id: 'ai-enabled',
    title: 'Enable AI Assistant',
    tab: 'ai',
    subtitle: 'AI Assistant',
    keywords: ['ai', 'assistant', 'chat']
  },
  {
    id: 'api-key-required',
    title: 'API Key Required',
    tab: 'ai',
    subtitle: 'AI Assistant',
    keywords: ['api key required', 'llm auth']
  },
  {
    id: 'openai-api-key',
    title: 'OpenAI API Key',
    tab: 'ai',
    subtitle: 'AI Assistant',
    keywords: ['openai key', 'api key', 'token']
  },
  {
    id: 'openai-api-url',
    title: 'API Base URL',
    tab: 'ai',
    subtitle: 'AI Assistant',
    keywords: ['api url', 'endpoint', 'openai compatible']
  },
  {
    id: 'openai-model',
    title: 'Model',
    tab: 'ai',
    subtitle: 'AI Assistant',
    keywords: ['model', 'gpt', 'llm']
  },
  {
    id: 'ai-reasoning-effort',
    title: 'Reasoning effort',
    tab: 'ai',
    subtitle: 'AI Assistant',
    keywords: ['reasoning', 'reasoning_effort', 'thinking', 'gpt-6']
  },
  {
    id: 'custom-system-message',
    title: 'System Message',
    tab: 'ai',
    subtitle: 'AI Assistant',
    keywords: ['prompt', 'system prompt', 'assistant behavior']
  },

  {
    id: 'immich-enabled',
    title: 'Enable Immich Integration',
    tab: 'immich',
    subtitle: 'Immich',
    keywords: ['immich', 'photos', 'integration']
  },
  {
    id: 'immichServerUrl',
    title: 'Immich Server URL',
    tab: 'immich',
    subtitle: 'Immich',
    keywords: ['immich url', 'server', 'photos']
  },
  {
    id: 'immichApiKey',
    title: 'Immich API Key',
    tab: 'immich',
    subtitle: 'Immich',
    keywords: ['immich key', 'immich token', 'api key']
  },

  {
    id: 'memosSearchCacheEnabled',
    title: 'Enable Memos Search Cache',
    tab: 'memos',
    subtitle: 'Memos',
    keywords: ['memos cache', 'notes cache', 'search cache', 'performance'],
    visibilityHint: 'Enable "Memos Integration" to edit this setting.'
  },
  {
    id: 'memosIncludeTags',
    title: 'Memos Include Tags',
    tab: 'memos',
    subtitle: 'Memos',
    keywords: ['memos include tags', 'memos tags', 'notes filter', 'include notes'],
    visibilityHint: 'Enable "Memos Integration" to edit this setting.'
  },
  {
    id: 'memosExcludeTags',
    title: 'Memos Exclude Tags',
    tab: 'memos',
    subtitle: 'Memos',
    keywords: ['memos exclude tags', 'memos tags', 'notes filter', 'hide notes'],
    visibilityHint: 'Enable "Memos Integration" to edit this setting.'
  },
  {
    id: 'mcpServerUrl',
    title: 'MCP Server URL',
    tab: 'mcp',
    subtitle: 'MCP',
    keywords: ['mcp', 'model context protocol', 'claude', 'chatgpt', 'ai client', 'server url']
  },
  {
    id: 'mcpApiToken',
    title: 'MCP API Token',
    tab: 'mcp',
    subtitle: 'MCP',
    keywords: ['mcp token', 'mcp', 'claude desktop', 'claude code', 'ai client token']
  }
]
