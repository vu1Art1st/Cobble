import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { TooltipProvider } from "@radix-ui/react-tooltip";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import { App } from "@/App";
import { AppA11y } from "@/components/workbench/AppA11y";
import "@/styles/globals.css";
import "@/styles/agent-chat.css";
import "@/styles/theme.css";
import { t } from "@/i18n";
import { installAuthFetch } from "@/lib/auth";

// Same-origin fetch wrapper: CSRF header, cookie credentials and 401 session-expiry event.
installAuthFetch();

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      retry: 1,
      staleTime: 5_000,
    },
  },
});

const root = document.getElementById("root");

if (root === null) {
  throw new Error(t("api.rootMissing"));
}

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <TooltipProvider delayDuration={500}><AppA11y /><App /></TooltipProvider>
    </QueryClientProvider>
  </StrictMode>,
);
