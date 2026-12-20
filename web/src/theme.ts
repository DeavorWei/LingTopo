import type { GlobalThemeOverrides } from 'naive-ui'
import { SYSTEM_FONT_FAMILY } from '@/utils/system_font'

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
    fontFamily: SYSTEM_FONT_FAMILY,
    fontFamilyMono: SYSTEM_FONT_FAMILY,
    borderRadius: '6px',
    borderRadiusSmall: '4px',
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
    heightTiny: '22px',
    heightSmall: '28px',
    heightMedium: '32px',
    heightLarge: '38px',
    fontSize: '13px',
    fontSizeMini: '11px',
    fontSizeTiny: '11.5px',
    fontSizeSmall: '12px',
    fontSizeMedium: '13px',
    fontSizeLarge: '14px',
    boxShadow1: '0 1px 2px rgba(15, 23, 42, 0.05)',
    boxShadow2: '0 8px 24px -4px rgba(15, 23, 42, 0.12), 0 2px 6px -1px rgba(15, 23, 42, 0.06)',
    boxShadow3: '0 20px 50px -12px rgba(15, 23, 42, 0.25), 0 8px 16px -4px rgba(15, 23, 42, 0.08)'
  },
  Button: {
    borderRadiusTiny: '5px',
    borderRadiusSmall: '6px',
    borderRadiusMedium: '7px',
    borderRadiusLarge: '8px',
    fontWeight: '500',
    fontSizeTiny: '11.5px',
    fontSizeSmall: '12px',
    fontSizeMedium: '13px',
    paddingTiny: '0 8px',
    paddingSmall: '0 10px',
    paddingMedium: '0 14px'
  },
  Card: {
    borderRadius: '10px',
    borderColor: '#E2E8F0',
    titleFontSizeMedium: '15px',
    titleFontWeight: '600',
    paddingMedium: '18px 22px',
    paddingLarge: '22px 24px'
  },
  Popover: {
    borderRadius: '10px',
    fontSize: '12px',
    padding: '10px 12px'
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
    borderRadius: '5px',
    fontSizeTiny: '11px',
    fontSizeSmall: '11.5px',
    fontSizeMedium: '12px',
    heightSmall: '20px'
  },
  Checkbox: {
    borderRadius: '3.5px',
    border: '1px solid #CBD5E1',
    fontSizeSmall: '12px',
    fontSizeMedium: '13px'
  },
  Radio: {
    buttonBorderRadius: '6px',
    buttonBorderColor: '#CBD5E1',
    fontSizeSmall: '12px',
    fontSizeMedium: '13px'
  },
  Input: {
    borderRadius: '6px',
    border: '1px solid #CBD5E1',
    borderHover: '1px solid #94A3B8',
    borderFocus: '1px solid #2563EB',
    paddingTiny: '0 7px',
    paddingSmall: '0 9px',
    fontSizeTiny: '11.5px',
    fontSizeSmall: '12px',
    fontSizeMedium: '13px'
  },
  Select: {
    peers: {
      InternalSelection: {
        borderRadius: '6px',
        border: '1px solid #CBD5E1',
        borderHover: '1px solid #94A3B8',
        borderActive: '1px solid #2563EB',
        borderFocus: '1px solid #2563EB',
        paddingSingle: '0 24px 0 9px',
        paddingMultiple: '2px 24px 0 6px',
        arrowSize: '14px',
        clearSize: '14px',
        fontSizeTiny: '11.5px',
        fontSizeSmall: '12px',
        fontSizeMedium: '13px'
      },
      InternalSelectMenu: {
        borderRadius: '8px',
        optionFontSizeTiny: '11.5px',
        optionFontSizeSmall: '12px',
        optionFontSizeMedium: '13px',
        optionHeightTiny: '24px',
        optionHeightSmall: '28px',
        optionHeightMedium: '32px',
        optionPaddingTiny: '0 8px',
        optionPaddingSmall: '0 10px'
      }
    }
  },
  Form: {
    labelFontWeight: '500',
    labelTextColor: '#334155',
    labelFontSizeTopSmall: '12px',
    labelFontSizeLeftSmall: '12px',
    labelFontSizeTopMedium: '13px'
  }
}
