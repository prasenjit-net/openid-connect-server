import { useQuery } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import AuthLayout from "../components/AuthLayout";
import ConsentScreen from "../components/ConsentScreen";
import ProtocolErrorScreen from "../components/ProtocolErrorScreen";
import { useAuth } from "../context/AuthContext";
import { usePendingApp } from "../hooks/usePendingApp";
import { api } from "../lib/api";
import { navigateExternal } from "../lib/navigation";

export default function OIDCContinuePage() {
  const auth = useAuth();
  const navigate = useNavigate();
  const search = useSearch({ from: "/oidc/continue" });
  // Not the current address: that is already the sign-in page while this page goes away.
  const here = `/oidc/continue?tx=${encodeURIComponent(search.tx)}`;
  const { app } = usePendingApp(here);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [leaving, setLeaving] = useState(false);

  useEffect(() => {
    if (!auth.loading && !auth.error && !auth.user) {
      void navigate({ to: "/login", search: { redirect: here }, replace: true });
    }
  }, [auth.loading, auth.error, auth.user, here, navigate]);

  const query = useQuery({
    queryKey: ["oidc-authorization", search.tx],
    queryFn: () => api.authorization(search.tx),
    enabled: !!auth.user,
    staleTime: 0,
    retry: false,
  });

  const complete = (result: { redirectTo?: string; responseMode?: string; formAction?: string }) => {
    if (!result.redirectTo) return;
    if (result.responseMode !== "form_post" || !result.formAction) { navigateExternal(result.redirectTo); return; }
    const values = new URL(result.redirectTo).searchParams; const form = document.createElement("form"); form.method = "post"; form.action = result.formAction;
    values.forEach((value, name) => { const input = document.createElement("input"); input.type = "hidden"; input.name = name; input.value = value; form.append(input); });
    document.body.append(form); form.submit();
  };
  useEffect(() => { if (query.data?.status === "complete") complete(query.data); }, [query.data]);

  const decide = async (approve: boolean, scopes: string[]) => {
    if (busy) return;
    setBusy(true); setError("");
    try {
      const result = await api.decideAuthorization(search.tx, { approve, scopes });
      if (result.redirectTo) { setLeaving(true); complete(result); }
      else setError(result.message || "Unable to complete this sign-in request.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to complete this sign-in request.");
    } finally {
      setBusy(false);
    }
  };

  if (auth.loading || !auth.user || query.isPending) return <Waiting label="Loading" app={app} />;
  if (query.isError) return <ProtocolErrorScreen message={query.error instanceof Error ? query.error.message : "Unable to load this sign-in request."} />;
  const { data } = query;
  if (data.status === "error") return <ProtocolErrorScreen message={data.message || "This sign-in request is no longer valid."} />;
  if (data.status === "complete") return <Waiting label="Redirecting" app={app} />;
  return <ConsentScreen app={{ id: data.clientId ?? "", name: data.clientName || "This application" }} user={auth.user} returnTo={data.returnTo} selfRegistered={data.selfRegistered} scopes={data.scopes ?? []} busy={busy} leaving={leaving} error={error} onDecide={(approve, scopes) => void decide(approve, scopes)} />;
}

function Waiting({ label, app }: { label: string; app?: { id: string; name: string } }) {
  return <AuthLayout cover={app ? { lead: "Signing in to", app } : { lead: "Sign in with" }}><div className="spinner mx-auto" role="status" aria-label={label} /></AuthLayout>;
}
