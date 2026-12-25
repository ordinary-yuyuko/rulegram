declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent
  export default component
}

interface ImportMetaEnv {
  readonly MADOUMAKI_BUILD_TAG?: string
  readonly MADOUMAKI_BUILD_COMMIT?: string
  readonly MADOUMAKI_BUILD_COMMIT_TIME?: string
  readonly MADOUMAKI_BUILD_DIRTY?: string
}
