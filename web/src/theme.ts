import type { GlobalThemeOverrides } from 'naive-ui'

export const lingTopoThemeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#2563EB',
    primaryColorHover: '#3B82F6',
    primaryColorPressed: '#1D4ED8',
    primaryColorSuppl: '#60A5FA',
    infoColor: '#0284C7',
    infoColorHover: '#0EA5E9',
    infoColorPressed: '#0369A1',
    successColor: '#059669',
    successColorHover: '#10B981',
    successColorPressed: '#047857',
    warningColor: '#D97706',
    warningColorHover: '#F59E0B',
    warningColorPressed: '#B45309',
    errorColor: '#DC2626',
    errorColorHover: '#EF4444',
    errorColorPressed: '#B91C1C',
    fontFamily:
      '"Inter", "PingFang SC", "Microsoft YaHei", -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
    fontFamilyMono: '"JetBrains Mono", "Cascadia Code", Consolas, Monaco, monospace',
    borderRadius: '8px',
    borderRadiusSmall: '6px',
    borderColor: '#E2E8F0',
    dividerColor: '#E2E8F0',
    bodyColor: '#F4F6FA',
    cardColor: '#FFFFFF',
    modalColor: '#FFFFFF',
    popoverColor: '#FFFFFF',
    tableColor: '#FFFFFF',
    tableHeaderColor: '#F8FAFC',
    tableColorHover: '#F1F5F9',
    tableColorStriped: '#FAFBFC',
    textColorBase: '#0F172A',
    textColor1: '#0F172A',
    textColor2: '#334155',
    textColor3: '#64748B',
    placeholderColor: '#94A3B8',
    heightSmall: '28px',
    heightMedium: '34px',
    heightLarge: '40px',
    fontSize: '13.5px',
    fontSizeSmall: '12.5px',
    fontSizeMedium: '13.5px',
    fontSizeLarge: '14.5px',
    boxShadow1: '0 1px 2px rgba(15, 23, 42, 0.05)',
    boxShadow2: '0 8px 24px -4px rgba(15, 23, 42, 0.12), 0 2px 6px -1px rgba(15, 23, 42, 0.06)',
    boxShadow3: '0 20px 50px -12px rgba(15, 23, 42, 0.25), 0 8px 16px -4px rgba(15, 23, 42, 0.08)'
  },
  Button: {
    borderRadiusSmall: '6px',
    borderRadiusMedium: '8px',
    borderRadiusLarge: '10px',
    fontWeight: '500',
    paddingSmall: '0 10px',
    paddingMedium: '0 14px'
  },
  Card: {
    borderRadius: '12px',
    borderColor: '#E2E8F0',
    titleFontSizeMedium: '16px',
    titleFontWeight: '600',
    paddingMedium: '18px 22px',
    paddingLarge: '22px 24px'
  },
  Modal: {
    boxShadow: '0 24px 60px -12px rgba(15, 23, 42, 0.28), 0 0 0 1px rgba(15, 23, 42, 0.06)'
  },
  Dialog: {
    borderRadius: '14px',
    padding: '22px 24px',
    titleFontSize: '16px',
    titleFontWeight: '600'
  },
  Drawer: {
    bodyPadding: '18px 22px',
    headerPadding: '16px 22px'
  },
  DataTable: {
    thColor: '#F8FAFC',
    thTextColor: '#475569',
    thFontWeight: '600',
    thPaddingSmall: '8px 10px',
    tdPaddingSmall: '7px 10px',
    thPaddingMedium: '10px 12px',
    tdPaddingMedium: '9px 12px',
    borderColor: '#E2E8F0',
    borderRadius: '8px'
  },
  Tabs: {
    tabFontWeightActive: '600',
    tabGapMediumBar: '24px',
    tabBorderColor: '#E2E8F0'
  },
  Tag: {
    borderRadius: '6px'
  },
  Input: {
    borderRadius: '8px',
    border: '1px solid #CBD5E1',
    borderHover: '1px solid #94A3B8',
    borderFocus: '1px solid #2563EB'
  },
  Form: {
    labelFontWeight: '500',
    labelTextColor: '#334155'
  }
}
