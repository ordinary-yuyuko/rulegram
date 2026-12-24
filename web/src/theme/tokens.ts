import type { GlobalThemeOverrides } from 'naive-ui'

export type ThemeName = 'light' | 'dark'

export const tokens = {
  dark: {
    bg: '#101319',
    side: '#0c1016',
    surface: '#161b23',
    'surface-2': '#1a202a',
    hover: '#222b3a',
    edge: '#293141',
    'edge-strong': '#46536a',
    ink: '#edf1f8',
    soft: '#b9c5d6',
    muted: '#8a9ab0',
    accent: '#87b5ff',
    fill: '#9bc3ff',
    'on-accent': '#101b31',
    'accent-soft': '#1b3150',
    good: '#96d99d',
    warning: '#e5bf75',
    red: '#ff9b9e',
    violet: '#c1a6f8',
    coral: '#f0a589',
    kv: '#62d0cd',
    canvas: '#111822',
    'canvas-from': '#111822',
    'node-shadow': '0 5px 14px #050a1729',
    'node-shadow-selected': '0 5px 14px #050a1744',
    grid: '#344154',
    'on-red': '#0c1016',
    mask: '#08111c9c',
    shadow: '0 18px 64px #04070b88',
  },
  light: {
    bg: '#f3e7d0',
    side: '#ede0c8',
    surface: '#fdf7e9',
    'surface-2': '#f5ebd7',
    hover: '#f0e3cb',
    edge: '#d4c1a1',
    'edge-strong': '#8e7555',
    ink: '#33251a',
    soft: '#503c2b',
    muted: '#68543d',
    accent: '#7d421d',
    fill: '#7d421d',
    'on-accent': '#fff8ed',
    'accent-soft': '#ecd6b5',
    good: '#365632',
    warning: '#744a0a',
    red: '#962735',
    violet: '#634265',
    coral: '#913e36',
    kv: '#1b6363',
    canvas: '#efe2c9',
    'canvas-from': '#f7ead2',
    'node-shadow': '0 5px 14px #050a1729',
    'node-shadow-selected': '0 5px 14px #050a1744',
    grid: '#baa279',
    'on-red': '#ffffff',
    mask: '#38261970',
    shadow: '0 18px 62px #54352038',
  },
} satisfies Record<ThemeName, Record<string, string>>

export const paper = {
  grain:
    "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='176' height='176' viewBox='0 0 176 176'%3E%3Cfilter id='grain' x='0' y='0' width='100%25' height='100%25'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='.77' numOctaves='3' stitchTiles='stitch'/%3E%3CfeColorMatrix type='matrix' values='0 0 0 0 .34 0 0 0 0 .22 0 0 0 0 .11 .22 0 0 0 -.062'/%3E%3C/filter%3E%3Crect width='176' height='176' filter='url(%23grain)'/%3E%3C/svg%3E\")",
  loginFrom: '#fcf0d8',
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
  root.style.setProperty('--login-from', name === 'light' ? paper.loginFrom : mix(t.accent, t.bg, 7))
  root.dataset.theme = name
  root.style.colorScheme = name
  root.style.backgroundColor = t.bg
  document.body.style.backgroundColor = t.bg
}

export const fonts = {
  sans: '"Adwaita Sans", "Aptos", "Segoe UI", "PingFang SC", "Noto Sans CJK SC", "Microsoft YaHei", sans-serif',
  mono: '"Adwaita Mono", "Cascadia Mono", Menlo, Consolas, "Noto Sans Mono CJK SC", monospace',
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
      borderRadius: '8px',
      borderRadiusSmall: '4px',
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
      borderRadiusMedium: '5px',
      borderRadiusSmall: '5px',
      borderRadiusLarge: '5px',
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
      borderRadius: '11px',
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
      borderRadius: '6px',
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
      borderRadius: '5px',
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
