import { useQuery } from "@tanstack/react-query";
import { Link, useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useState, type ReactNode } from "react";
import AuthLayout, { AuthTitle, FormError } from "../components/AuthLayout";
import { useAuth } from "../context/AuthContext";
import { api, ApiError } from "../lib/api";
import { dropToken, keepToken, keptToken } from "../lib/verificationToken";

const cover = { lead: "Verify your email for" };
const Text = ({ children, alert }: { children: ReactNode; alert?: boolean }) => <p role={alert ? "alert" : undefined} className="mb-6 text-sm leading-relaxed text-ink-muted">{children}</p>;

export default function VerifyEmailPage() {
  const auth = useAuth();
  const navigate = useNavigate();
  // The token is in the fragment so that browsers never send it in a page request.
  // It is kept here because the address is already the sign-in page's while this page goes away.
  const { hash } = useLocation();
  const [token, setToken] = useState(() => hash || keptToken());
  if (hash && hash !== token) setToken(hash);
  const [switching, setSwitching] = useState(false);
  const [switchError, setSwitchError] = useState("");

  const signedOut = !auth.loading && !auth.error && !auth.user;
  useEffect(() => {
    if (!signedOut || !token) return;
    keepToken(token);
    void navigate({ to: "/login", search: { redirect: "/verify-email" }, replace: true });
  }, [signedOut, token, navigate]);

  // A query, so that the link is submitted once even if this page renders twice.
  const query = useQuery({
    queryKey: ["verify-email", auth.user?.id, token],
    queryFn: async () => {
      await api.confirmEmailVerification(token);
      await auth.refresh();
      return true;
    },
    // Signing out clears the result, which must not submit the link again.
    enabled: !!auth.user && !!token && !switching,
    retry: false,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const code = query.error instanceof ApiError ? query.error.code : "";

  // This ends only the session here. The usual sign-out can lead through other
  // pages, which would not come back to this one.
  const switchAccount = async () => {
    if (switching) return;
    setSwitching(true); setSwitchError("");
    try { await api.logout(); auth.forget(); }
    catch (error) { setSwitchError(error instanceof Error ? error.message : "Unable to sign out."); setSwitching(false); }
  };

  if (!token || code === "INVALID_VERIFICATION_LINK") return <AuthLayout cover={cover}>
    <AuthTitle>This link does not work</AuthTitle>
    {auth.user?.email_verified
      ? <Text alert>Verification links work once. Your email address is already verified, so there is nothing else to do.</Text>
      : <Text alert>Verification links work once and expire after 24 hours. They also stop working when a newer link is sent or the account&apos;s email changes. To get a new one, choose &quot;Verify email&quot; on your profile page.</Text>}
    <Link to="/profile" className="btn btn-primary">Go to your profile</Link>
  </AuthLayout>;
  if (auth.error) return <AuthLayout cover={cover}>
    <AuthTitle>Unable to check your session</AuthTitle>
    <Text alert>Check your connection and try again.</Text>
    <button type="button" className="btn btn-primary" onClick={() => void auth.refresh()}>Retry</button>
  </AuthLayout>;
  if (!auth.user || query.isFetching || query.isPending) return <AuthLayout cover={cover}><div className="spinner mx-auto" role="status" aria-label="Verifying your email" /></AuthLayout>;
  if (code === "WRONG_ACCOUNT") return <AuthLayout cover={cover}>
    <AuthTitle>This link is for another account</AuthTitle>
    <Text alert>You are signed in as <span className="break-all">{auth.user.email}</span>. To use the link, sign in to the account it was sent for. Nothing has been verified, and the link still works.</Text>
    <div className="flex flex-col gap-3">
      <FormError>{switchError}</FormError>
      <button type="button" className="btn btn-primary" disabled={switching} onClick={() => void switchAccount()}>{switching ? "Signing out…" : "Sign in to another account"}</button>
      <Link to="/" className="btn btn-secondary" onClick={dropToken}>Stay signed in</Link>
    </div>
  </AuthLayout>;
  if (query.isError) return <AuthLayout cover={cover}>
    <AuthTitle>Your email is not verified yet</AuthTitle>
    <Text alert>{query.error.message}</Text>
    <button type="button" className="btn btn-primary" onClick={() => void query.refetch()}>Try again</button>
  </AuthLayout>;
  return <AuthLayout cover={cover}>
    <AuthTitle>Your email is verified</AuthTitle>
    <Text><span className="break-all">{auth.user.email}</span> is now verified.</Text>
    <Link to="/" className="btn btn-primary">Continue</Link>
  </AuthLayout>;
}
