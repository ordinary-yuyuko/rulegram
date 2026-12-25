import type { GlobalThemeOverrides } from 'naive-ui'

export type ThemeName = 'light' | 'dark'

export const tokens = {
  dark: {
    bg: '#0e1022',
    side: '#0a0b1a',
    surface: '#14172c',
    'surface-2': '#1a1e37',
    hover: '#242949',
    edge: '#2b3052',
    'edge-strong': '#4f5682',
    ink: '#eee8d8',
    soft: '#c6bfac',
    muted: '#9b96ae',
    accent: '#dcb96a',
    fill: '#d8b25c',
    'on-accent': '#1a1406',
    'accent-soft': '#2e2a2c',
    good: '#8fd4a5',
    warning: '#f2a65a',
    red: '#ff8e98',
    violet: '#b9a6ff',
    coral: '#f7a98a',
    kv: '#6fd5c9',
    canvas: '#090a18',
    'canvas-from': '#161a3a',
    'node-shadow': '0 6px 18px #02030c8c',
    'node-shadow-selected': '0 8px 26px #02030cb3',
    grid: '#2f3562',
    'on-red': '#1a0a0e',
    mask: '#04050eb8',
    shadow: '0 20px 64px #01020acc',
  },
  light: {
    bg: '#f1e9d6',
    side: '#e9dfc6',
    surface: '#fbf6ea',
    'surface-2': '#f4ecd9',
    hover: '#ece1c8',
    edge: '#d5c6a3',
    'edge-strong': '#9a855c',
    ink: '#221c35',
    soft: '#453d58',
    muted: '#625972',
    accent: '#7a5a0e',
    fill: '#2b2856',
    'on-accent': '#f8efd6',
    'accent-soft': '#eedfb6',
    good: '#2d6a3e',
    warning: '#9a4c00',
    red: '#a51f3a',
    violet: '#5b3d92',
    coral: '#a2402a',
    kv: '#16656a',
    canvas: '#eee4cc',
    'canvas-from': '#f9f2e1',
    'node-shadow': '0 5px 14px #3a2c1424',
    'node-shadow-selected': '0 7px 20px #3a2c143d',
    grid: '#c9b689',
    'on-red': '#ffffff',
    mask: '#221c3570',
    shadow: '0 18px 60px #3a2c1440',
  },
} satisfies Record<ThemeName, Record<string, string>>

export const paper = {
  grain:
    "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='176' height='176' viewBox='0 0 176 176'%3E%3Cfilter id='grain' x='0' y='0' width='100%25' height='100%25'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='.77' numOctaves='3' stitchTiles='stitch'/%3E%3CfeColorMatrix type='matrix' values='0 0 0 0 .34 0 0 0 0 .22 0 0 0 0 .11 .22 0 0 0 -.062'/%3E%3C/filter%3E%3Crect width='176' height='176' filter='url(%23grain)'/%3E%3C/svg%3E\")",
}

function channels(hex: string): number[] {
  const h = hex.slice(1)
  return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16))
}

// 与 CSS color-mix(in srgb, a p%, b) 相同的线性混合；Naive UI 需要具体色值才能推导自身的派生色
export function mix(a: string, b: string, percent: number): string {
  const ca = channels(a)
  const cb = channels(b)
  const p = percent / 100
  return `#${ca.map((v, i) => Math.round(v * p + cb[i] * (1 - p)).toString(16).padStart(2, '0')).join('')}`
}

export function applyTokens(name: ThemeName) {
  const root = document.documentElement
  const t = tokens[name]
  for (const [k, v] of Object.entries(t)) root.style.setProperty(`--${k}`, v)
  root.style.setProperty('--paper-grain', name === 'light' ? paper.grain : 'none')
  root.dataset.theme = name
  root.style.colorScheme = name
  root.style.backgroundColor = t.bg
  document.body.style.backgroundColor = t.bg
}

export const fonts = {
  sans: '"Adwaita Sans", "Aptos", "Segoe UI", "PingFang SC", "Noto Sans CJK SC", "Microsoft YaHei", sans-serif',
  mono: '"Adwaita Mono", "Cascadia Mono", Menlo, Consolas, "Noto Sans Mono CJK SC", monospace',
  display: '"Noto Serif CJK SC", "Source Han Serif SC", "Songti SC", "Noto Serif", Georgia, serif',
}

export function themeOverrides(name: ThemeName): GlobalThemeOverrides {
  const t = tokens[name]
  const fillHover = mix(t.fill, t.ink, 85)
  const redHover = mix(t.red, t.ink, 88)
  const status = (key: 'primary' | 'info' | 'success' | 'warning' | 'error', color: string) => ({
    [`${key}Color`]: color,
    [`${key}ColorHover`]: mix(color, t.ink, 85),
    [`${key}ColorPressed`]: mix(color, t.ink, 75),
    [`${key}ColorSuppl`]: mix(color, t.ink, 85),
  })
  return {
    common: {
      ...status('primary', t.accent),
      ...status('info', t.accent),
      ...status('success', t.good),
      ...status('warning', t.warning),
      ...status('error', t.red),
      bodyColor: t.bg,
      cardColor: t.surface,
      tableColor: t.surface,
      modalColor: t.surface,
      popoverColor: t.surface,
      tableHeaderColor: t['surface-2'],
      tableColorHover: t['surface-2'],
      inputColor: t.bg,
      borderColor: t.edge,
      dividerColor: t.edge,
      hoverColor: t.hover,
      textColorBase: t.ink,
      textColor1: t.ink,
      textColor2: t.soft,
      textColor3: t.muted,
      placeholderColor: t.muted,
      fontFamily: fonts.sans,
      fontFamilyMono: fonts.mono,
      fontSize: '14px',
      lineHeight: '1.5',
      fontWeightStrong: '650',
      borderRadius: '6px',
      borderRadiusSmall: '3px',
      boxShadow2: t.shadow,
      boxShadow3: t.shadow,
    },
    Layout: { siderColor: t.side, headerColor: t.side, footerColor: t.side, color: t.bg },
    Button: {
      heightMedium: '34px',
      heightSmall: '29px',
      paddingMedium: '0 11px',
      paddingSmall: '0 9px',
      fontSizeMedium: '12px',
      fontSizeSmall: '11px',
      fontSizeLarge: '13px',
      heightLarge: '41px',
      borderRadiusMedium: '4px',
      borderRadiusSmall: '4px',
      borderRadiusLarge: '4px',
      fontWeight: '600',
      iconMarginTiny: '8px',
      iconMarginSmall: '8px',
      iconMarginMedium: '8px',
      iconMarginLarge: '8px',
      color: t.surface,
      colorHover: t.hover,
      colorPressed: t.hover,
      colorFocus: t.surface,
      textColor: t.ink,
      textColorHover: t.ink,
      textColorPressed: t.ink,
      textColorFocus: t.ink,
      border: `1px solid ${t['edge-strong']}`,
      borderHover: `1px solid ${t['edge-strong']}`,
      borderPressed: `1px solid ${t['edge-strong']}`,
      borderFocus: `1px solid ${t.accent}`,
      rippleColor: '#0000',
      colorPrimary: t.fill,
      colorHoverPrimary: fillHover,
      colorPressedPrimary: fillHover,
      colorFocusPrimary: t.fill,
      colorDisabledPrimary: t.fill,
      textColorPrimary: t['on-accent'],
      textColorHoverPrimary: t['on-accent'],
      textColorPressedPrimary: t['on-accent'],
      textColorFocusPrimary: t['on-accent'],
      textColorDisabledPrimary: t['on-accent'],
      borderPrimary: `1px solid ${t.fill}`,
      borderHoverPrimary: `1px solid ${t.fill}`,
      borderPressedPrimary: `1px solid ${t.fill}`,
      borderFocusPrimary: `1px solid ${t.fill}`,
      borderDisabledPrimary: `1px solid ${t.fill}`,
      rippleColorPrimary: '#0000',
      colorError: t.red,
      colorHoverError: redHover,
      colorPressedError: redHover,
      colorFocusError: t.red,
      colorDisabledError: t.red,
      textColorError: t['on-red'],
      textColorHoverError: t['on-red'],
      textColorPressedError: t['on-red'],
      textColorFocusError: t['on-red'],
      textColorDisabledError: t['on-red'],
      borderError: `1px solid ${t.red}`,
      borderHoverError: `1px solid ${t.red}`,
      borderPressedError: `1px solid ${t.red}`,
      borderFocusError: `1px solid ${t.red}`,
      borderDisabledError: `1px solid ${t.red}`,
      rippleColorError: '#0000',
      opacityDisabled: '.48',
    },
    Dialog: {
      borderRadius: '8px',
      padding: '17px 19px 19px',
      titleFontSize: '18px',
      contentMargin: '8px 0 17px',
      iconSize: '22px',
      closeMargin: '17px 15px 0 0',
      textColor: t.muted,
      border: `1px solid ${t['edge-strong']}`,
      iconColorError: t.red,
      iconColorWarning: t.warning,
      actionSpace: '8px',
      boxShadow: t.shadow,
      peers: {
        Button: { heightSmall: '34px', paddingSmall: '0 11px', fontSizeSmall: '12px' },
      },
    },
    Message: {
      padding: '10px 14px',
      borderRadius: '5px',
      fontSize: '13px',
      minWidth: '0',
      color: t.surface,
      colorSuccess: t.surface,
      colorError: t.surface,
      colorInfo: t.surface,
      colorWarning: t.surface,
      textColor: t.ink,
      textColorSuccess: t.good,
      textColorError: t.red,
      textColorWarning: t.warning,
      textColorInfo: t.accent,
      iconColorSuccess: t.good,
      iconColorError: t.red,
      iconColorWarning: t.warning,
      iconColorInfo: t.accent,
      boxShadow: t.shadow,
      boxShadowSuccess: t.shadow,
      boxShadowError: t.shadow,
      boxShadowInfo: t.shadow,
      boxShadowWarning: t.shadow,
    },
    Alert: {
      borderRadius: '4px',
      fontSize: '12px',
      padding: '7px 9px',
      titleFontSize: '13px',
      iconSize: '18px',
      iconMargin: '9px 8px 0 12px',
      colorWarning: mix(t.warning, t.surface, 9),
      borderWarning: `1px solid ${mix(t.warning, t.edge, 26)}`,
      contentTextColorWarning: t.warning,
      iconColorWarning: t.warning,
      colorError: mix(t.red, t.surface, 9),
      borderError: `1px solid ${mix(t.red, t.edge, 26)}`,
      contentTextColorError: t.red,
      iconColorError: t.red,
      colorSuccess: mix(t.good, t.surface, 9),
      borderSuccess: `1px solid ${mix(t.good, t.edge, 26)}`,
      contentTextColorSuccess: t.good,
      iconColorSuccess: t.good,
    },
    Spin: { color: t.accent },
  }
}
