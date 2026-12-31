import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import UserEditor from "../components/UserEditor";
import { useUserSearch } from "../context/UserSearchContext";
import { useToast } from "../context/ToastContext";
import { api, type UserInput } from "../lib/api";

export default function UserCreatePage() {
  const client = useQueryClient();
  const navigate = useNavigate();
  const { push } = useToast();
  const { reset } = useUserSearch();
  const save = async (input: UserInput, password: string) => {
    const user = await api.createUser({ ...input, password });
    client.setQueryData(["user", user.id], user);
    reset();
    push("success", "User created.");
    // Replace the create entry: browser Back from the new detail returns to search.
    await navigate({ to: "/users/$userId", params: { userId: user.id }, replace: true });
  };
  return <>
    <Link to="/users" className="link self-start text-sm">← Back to user search</Link>
    <UserEditor user={null} onSave={save} onCancel={() => { void navigate({ to: "/users" }); }} />
  </>;
}
