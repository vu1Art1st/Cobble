/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_CAIRN_API_BASE?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
