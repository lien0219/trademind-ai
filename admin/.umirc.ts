import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { defineConfig } from '@umijs/max';
import { createStaticLightThemeConfig } from './src/theme/themeConfig';
import routes from './config/routes';
import { productionCatalog } from './src/i18n/dictionaries';
import { packCatalog } from './src/i18n/translationCatalog';

const lightTheme = createStaticLightThemeConfig();

export default defineConfig({
  title: '贸灵 TradeMind',
  npmClient: 'npm',
  antd: {
    appConfig: {},
    configProvider: {
      theme: lightTheme,
    },
  },
  access: {},
  model: {},
  initialState: {},
  request: {},
  layout: {
    /** 侧栏/顶栏品牌仅在 `app.tsx` 的 `logo` 中渲染，此处不设 title，避免与 logo 内文案重复 */
    title: false,
    locale: false,
    layout: 'mix',
    navTheme: 'light',
    fixedHeader: true,
    fixSiderbar: true,
    contentWidth: 'Fluid',
  },
  routes,
  define: {
    __TM_ADMIN_VERSION__: readFileSync(resolve(__dirname, '../deploy/IMAGE_VERSION'), 'utf8').trim(),
    ...(process.env.NODE_ENV === 'production'
      ? { __TM_TRANSLATION_COLUMNS__: packCatalog(productionCatalog()) }
      : {}),
  },
  // Emit the six bundled dictionaries directly in the app's UTF-8 encoding.
  jsMinifierOptions: { charset: 'utf8' },
  devtool: process.env.NODE_ENV === 'production' ? false : 'source-map',
  proxy: {
    '/.well-known/oauth-': { target: 'http://127.0.0.1:8080', changeOrigin: true },
    '/api': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
    '/static': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
  },
});
