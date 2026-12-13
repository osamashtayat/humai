interface ImportMetaEnv {
  /** `off` sends /ws and /api to the Go server through the dev proxy instead of MSW. */
  readonly VITE_MOCKS?: 'on' | 'off'
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
