import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import { migratingStorage } from "@/lib/persist-storage";
import type { CobbleTurnResponse } from "@/types/domain";
export type ViewId = "chat" | "cases" | "evidence" | "device" | "network" | "tools" | "automation" | "audit";
export type ThemeMode = "dark" | "light";
interface WorkspaceState {
  activeView: ViewId; theme: ThemeMode; selectedCaseId: string | null; activeTaskByCase: Record<string, string>; selectedEvidenceId: string | null; selectedToolRunId: string | null; draftGoal: string; mobileInspectorOpen: boolean; lastTurnByTask: Record<string, CobbleTurnResponse>;
  setActiveView: (view: ViewId) => void; setTheme: (theme: ThemeMode) => void; toggleTheme: () => void; selectCase: (caseId: string | null) => void; setActiveTask: (caseId: string, taskId: string) => void; clearActiveTask: (caseId: string) => void; selectEvidence: (evidenceId: string | null) => void; selectToolRun: (toolRunId: string | null) => void; setMobileInspectorOpen: (open: boolean) => void; setDraftGoal: (goal: string) => void; setLastTurn: (turn: CobbleTurnResponse) => void;
}
export const useWorkspaceStore = create<WorkspaceState>()(persist((set, get) => ({
  activeView: "chat", theme: "light", selectedCaseId: null, activeTaskByCase: {}, selectedEvidenceId: null, selectedToolRunId: null, draftGoal: "", mobileInspectorOpen: false, lastTurnByTask: {},
  setActiveView: (activeView) => set({ activeView }), setTheme: (theme) => set({ theme }), toggleTheme: () => set({ theme: get().theme === "dark" ? "light" : "dark" }),
  selectCase: (caseId) => set({ selectedCaseId: caseId, selectedEvidenceId: null, selectedToolRunId: null }),
  setActiveTask: (caseId, taskId) => set((state) => ({ activeTaskByCase: { ...state.activeTaskByCase, [caseId]: taskId } })),
  clearActiveTask: (caseId) => set((state) => { const activeTaskByCase = { ...state.activeTaskByCase }; delete activeTaskByCase[caseId]; return { activeTaskByCase }; }),
  selectEvidence: (selectedEvidenceId) => set({ selectedEvidenceId }), selectToolRun: (selectedToolRunId) => set({ selectedToolRunId }), setMobileInspectorOpen: (mobileInspectorOpen) => set({ mobileInspectorOpen }), setDraftGoal: (draftGoal) => set({ draftGoal }),
  setLastTurn: (turn) => set((state) => ({ lastTurnByTask: { ...state.lastTurnByTask, [turn.task_id]: turn } })),
}), { name: "cobble-workspace", storage: createJSONStorage(() => migratingStorage("cobble-workspace", "cairnre-workspace")), partialize: (state) => ({ activeView: state.activeView, theme: state.theme, selectedCaseId: state.selectedCaseId, activeTaskByCase: state.activeTaskByCase }) }));
