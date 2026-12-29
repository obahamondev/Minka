export default defineNuxtConfig({
  ssr: false,
  devtools: { enabled: false },
  modules: ['shadcn-nuxt'],
  shadcn: { prefix: '', componentDir: './app/components/ui' },
  app: { baseURL: '/', buildAssetsDir: '/_minka/', head: { title: 'Minka · Software Factory', htmlAttrs: { lang: 'en' }, meta: [{name:'viewport',content:'width=device-width, initial-scale=1'}], link:[{rel:'icon',href:'/favicon.svg'}]}},
  css: ['~/assets/main.css'],
  spaLoadingTemplate: false,
  experimental: { payloadExtraction: false },
  nitro: { prerender: { routes: ['/'], crawlLinks: false } },
  vite: { build: { license: { fileName: '_minka/notices.json' }, sourcemap: false, assetsInlineLimit: 0 } }
})
