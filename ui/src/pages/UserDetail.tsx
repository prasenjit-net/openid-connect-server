import { UserOAuthPermissions } from "../components/OAuthPermissions";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import AccessCard from "../components/AccessCard";
import Banner from "../components/Banner";
import OpenSessionsCard from "../components/OpenSessionsCard";
import PageTitle from "../components/PageTitle";
import Seal from "../components/Seal";
import SendEmailVerification from "../components/SendEmailVerification";
import SendPasswordReset from "../components/SendPasswordReset";
import UserEditor from "../components/UserEditor";
import { useAuth } from "../context/AuthContext";
import { useToast } from "../context/ToastContext";
import { useUserSearch } from "../context/UserSearchContext";
import { refreshActivity } from "../lib/activity";
import { api, type UserInput } from "../lib/api";
import { passportLine } from "../lib/format";

export default function UserDetailPage() {
  const { userId } = useParams({ from: "/authenticated/users/$userId" });
  const client = useQueryClient();
  const auth = useAuth();
  const { push } = useToast();
  const { updateResult, removeResult } = useUserSearch();
  const navigate = useNavigate();
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState("");
  const [verificationsSent, setVerificationsSent] = useState(0);
  const query = useQuery({ queryKey: ["user", userId], queryFn: () => api.user(userId) });

  const save = async (input: UserInput) => {
    const saved = await api.updateUser(userId, input);
    client.setQueryData(["user", userId], saved);
    updateResult(saved);
    push("success", "User updated.");
    void refreshActivity(client);
    await auth.refresh();
  };
  const remove = async () => {
    if (deleting) return;
    setDeleting(true); setDeleteError("");
    try {
      await api.deleteUser(userId);
      removeResult(userId);
      client.removeQueries({ queryKey: ["user", userId] });
      push("success", "User deleted.");
      await auth.refresh();
      await navigate({ to: "/users", replace: true });
    } catch (error) {
      setDeleteError(error instanceof Error ? error.message : "Unable to delete user.");
    } finally { setDeleting(false); }
  };

  return <>
    <Link to="/users" className="link self-start text-sm">← Back to user search</Link>
    {!query.data && <PageTitle>User</PageTitle>}
    {query.isPending ? <div role="status" className="card flex items-center gap-3"><div className="spinner" />Loading user…</div> : query.isError ? <section className="card" role="alert"><p className="mb-3 text-sm text-err">{query.error.message}</p><button className="btn btn-secondary" onClick={() => void query.refetch()}>Retry</button></section> : <>
      <Banner seal={<Seal id={query.data.id} name={query.data.name} kind="person" size={112} />} title={query.data.name}
        actions={<Link className="btn btn-secondary" to="/audit" search={{ q: userId }}>View audit log</Link>}
        foot={<p aria-hidden="true" className="mt-6 overflow-hidden border-t border-line-strong pt-3.5 font-mono text-sm font-semibold tracking-widest whitespace-nowrap sm:text-base">{passportLine(query.data.name, query.data.sub ?? query.data.id)}</p>}>
        <dl className="grid max-w-3xl gap-x-8 gap-y-3 sm:grid-cols-3">
          {([["Email", `${query.data.email}${query.data.email_verified ? "" : " (not verified)"}`], ["Role", query.data.role === "admin" ? "Admin" : "User"], ["Status", query.data.active ? "Active" : "Disabled"], ["Account created", new Date(query.data.createdAt).toLocaleString()], ["Last changed", new Date(query.data.updatedAt).toLocaleString()], ["Subject", query.data.sub ?? query.data.id]] as const).map(([label, value]) =>
            <div key={label} className="min-w-0"><dt className="text-sm text-ink-muted">{label}</dt><dd className="font-semibold break-all">{value}</dd></div>)}
        </dl>
      </Banner>
      <div className="grid items-start gap-5 lg:grid-cols-2"><AccessCard about="person" id={userId} /><OpenSessionsCard user={query.data} /></div>
      <UserEditor key={query.data.id} user={query.data} verificationsSent={verificationsSent} onSave={save} onCancel={() => { void navigate({ to: "/users" }); }} />
      <UserOAuthPermissions id={userId} />
      {auth.user?.id !== userId && <SendEmailVerification user={query.data} onSent={() => setVerificationsSent((count) => count + 1)} />}
      {auth.user?.id !== userId && <SendPasswordReset user={query.data} />}
      <section className="card">
        <h2 className="mb-3 font-semibold">Delete user</h2>
        {confirmDelete ? <div role="alertdialog" aria-labelledby="delete-title" aria-describedby="delete-description">
          <h3 id="delete-title" className="font-medium">Delete {query.data.name}?</h3>
          <p id="delete-description" className="my-3 text-sm text-ink-muted">This permanently deletes {query.data.email} and signs them out of all devices.</p>
          {deleteError && <p role="alert" className="mb-3 text-sm text-err">{deleteError}</p>}
          <div className="flex gap-2"><button className="btn btn-danger" disabled={deleting} onClick={() => void remove()}>{deleting ? "Deleting…" : "Confirm delete"}</button><button className="btn btn-secondary" disabled={deleting} onClick={() => setConfirmDelete(false)}>Keep user</button></div>
        </div> : <button className="btn btn-danger" onClick={() => setConfirmDelete(true)}>Delete user</button>}
      </section>
    </>}
  </>;
}
