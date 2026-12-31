import AuthLayout, { AuthTitle } from "./AuthLayout";

export default function ProtocolErrorScreen({ message }: { message: string }) {
  return <AuthLayout cover={{ lead: "Stopped by", note: "Nothing was shared", broken: true }}>
    <section role="alert"><AuthTitle hint={message}>This sign-in request can't be completed</AuthTitle></section>
  </AuthLayout>;
}
