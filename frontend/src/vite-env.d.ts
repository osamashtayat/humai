/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** `off` turns the dev mocks off so the app talks to the real server through the Vite proxy. */
  readonly VITE_MOCKS?: 'on' | 'off';
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
