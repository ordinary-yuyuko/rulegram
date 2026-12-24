declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent
  export default component
}

interface ImportMetaEnv {
  readonly RULEGRAM_BUILD_TAG?: string
  readonly RULEGRAM_BUILD_COMMIT?: string
  readonly RULEGRAM_BUILD_COMMIT_TIME?: string
  readonly RULEGRAM_BUILD_DIRTY?: string
}
