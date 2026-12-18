/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_COBBLE_API_BASE?: string;
  /** @deprecated ADR-0032: use VITE_COBBLE_API_BASE. Still read for one release cycle. */
  readonly VITE_CAIRN_API_BASE?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
