import { QueryClientProvider } from "@tanstack/react-query";
import { ReactQueryDevtools } from "@tanstack/react-query-devtools";
import { RouterProvider } from "@tanstack/react-router";
import ErrorBoundary from "./components/ErrorBoundary";
import { AuthProvider } from "./context/AuthContext";
import { ConfigProvider, useConfig } from "./context/ConfigContext";
import { ThemeProvider } from "./context/ThemeContext";
import { ToastProvider } from "./context/ToastContext";
import { queryClient } from "./lib/queryClient";
import SetupPage from "./pages/Setup";
import { router } from "./router";

function Main() {
  const { setup } = useConfig();
  if (setup) return <SetupPage status={setup} onDone={() => router.navigate({ to: "/login", search: { redirect: "/" }, replace: true })} />;
  return <AuthProvider><RouterProvider router={router} /></AuthProvider>;
}

// Configuration supplies the server default before the theme and routes render.
export default function App() {
  return (
    <ErrorBoundary>
      <ToastProvider>
        <QueryClientProvider client={queryClient}>
          <ConfigProvider>
            <ThemeProvider>
              <Main />
            </ThemeProvider>
          </ConfigProvider>
          {import.meta.env.DEV ? <ReactQueryDevtools initialIsOpen={false} /> : null}
        </QueryClientProvider>
      </ToastProvider>
    </ErrorBoundary>
  );
}
