import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import { migratingStorage } from "@/lib/persist-storage";
import { createDefaultToolConfig } from "@/lib/tool-config";
import type { ToolActionDraft, ToolConfigDraft } from "@/types/tool-config";

interface ToolConfigState {
  draft: ToolConfigDraft;
  updateAction: (actionId: string, patch: Partial<ToolActionDraft>) => void;
  replaceDraft: (draft: ToolConfigDraft) => void;
  resetDraft: () => void;
  saveDraft: () => void;
}

export const useToolConfigStore = create<ToolConfigState>()(
  persist(
    (set) => ({
      draft: createDefaultToolConfig(),
      updateAction: (actionId, patch) =>
        set((state) => ({
          draft: {
            ...state.draft,
            updated_at: new Date().toISOString(),
            actions: state.draft.actions.map((action) =>
              action.id === actionId ? { ...action, ...patch } : action,
            ),
          },
        })),
      replaceDraft: (draft) => set({ draft }),
      resetDraft: () => set({ draft: createDefaultToolConfig() }),
      saveDraft: () =>
        set((state) => ({
          draft: {
            ...state.draft,
            updated_at: new Date().toISOString(),
          },
        })),
    }),
    {
      name: "cobble-tool-config-draft",
      storage: createJSONStorage(() => migratingStorage("cobble-tool-config-draft", "cairnre-tool-config-draft")),
    },
  ),
);
