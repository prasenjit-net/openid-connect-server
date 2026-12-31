import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, type User } from "./lib/api";
import type { LogoutNotice, SessionApp, SessionRecord } from "./lib/sessions";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const user: User = { id: "user", name: "User", email: "user@example.com", role: "user", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
const app: SessionApp = {id:"app-1",clientId:"ledgerline",clientName:"Ledgerline",status:"active",createdAt:"2026-01-01T08:00:00Z",notices:[]};
const row: SessionRecord = {id:"session-1",userId:"user",userName:"User",status:"active",current:false,device:"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0",createdAt:"2026-01-01T08:00:00Z",lastSeenAt:"2026-01-01T09:00:00Z",expiresAt:"2026-01-01T16:00:00Z",endedAt:"0001-01-01",apps:[app]};
const ended: SessionRecord = {...row,status:"ended",endedAt:"2026-01-01T10:00:00Z",reason:"admin_logout",endedBy:{kind:"user",id:"ines",name:"Ines Admin"}};
const endedApp = (clientName: string, notices: Partial<LogoutNotice>[], more: Partial<SessionApp> = {}): SessionApp => ({...app,id:clientName,clientId:clientName.toLowerCase(),clientName,status:"ended",endedAt:ended.endedAt,reason:ended.reason,endedBy:ended.endedBy,notices:notices.map((notice,index)=>({id:`${clientName}-${index}`,channel:"backchannel",status:"pending",at:"2026-01-01T10:00:00Z",...notice})),...more});
const show = (...records: SessionRecord[]) => vi.mocked(api.sessions).mockResolvedValue({records,total:records.length,page:1,pageSize:10});
beforeEach(() => {
 HTMLDialogElement.prototype.showModal = function(){this.setAttribute("open","");};
 HTMLDialogElement.prototype.close = function(){this.removeAttribute("open");};
 vi.spyOn(api,"sessions"); show(row);
 for (const call of ["endSession","endUserSessions","revokeAppAccess"] as const) vi.spyOn(api,call).mockResolvedValue({localOutcome:"ended",deliveryStatus:"pending_or_unconfirmed"});
});
function setup(path = "/sessions") {
 vi.spyOn(api,"session").mockResolvedValue({user:{...user,role:path === "/sessions" ? "user" : "admin"},csrfToken:"csrf",expiresAt:new Date(Date.now()+3600000).toISOString()});
 const testRouter = createRouter({routeTree:router.routeTree,history:createMemoryHistory({initialEntries:[path]})});
 render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}})}><ToastProvider><AuthProvider><RouterProvider router={testRouter}/></AuthProvider></ToastProvider></QueryClientProvider>);
 return testRouter;
}
/** The first session. The top bar has a "Sign out" of its own. */
const card = async () => within(within(await screen.findByRole("list",{name:"Sessions"})).getAllByRole("listitem")[0]);
const apps = async () => (await card()).getAllByRole("listitem").map(item=>item.textContent);
const press = async (name: string, index = 0) => userEvent.click((await card()).getAllByRole("button",{name})[index]);

it("asks before signing out, and keeps the other sessions",async()=>{
 setup();await press("Sign out");
 const dialog = screen.getByRole("dialog",{name:"Sign out of Firefox on Windows?"});
 expect(dialog).toHaveTextContent("Ends your session in Firefox on Windows, and tells its apps");
 expect(within(dialog).queryByRole("checkbox")).not.toBeInTheDocument(); // nothing would stay
 expect(api.endSession).not.toHaveBeenCalled();
 await userEvent.click(within(dialog).getByRole("button",{name:"Sign out"}));
 expect(await screen.findByText("Signed out.")).toBeInTheDocument();
 expect(vi.mocked(api.endSession).mock.calls).toEqual([["op-sessions","session-1",false,{password:"",revokeOffline:false}]]);
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
it("offers to end what would stay after signing out, which needs the password",async()=>{
 show({...row,apps:[{...app,offlineUntil:"2026-02-01T12:00:00Z",accessId:"access-1"},{...app,id:"app-2",clientName:"Till",offlineUntil:"2026-02-01T12:00:00Z"}]});
 setup("/activity/sessions");await press("Sign out");
 const dialog = within(screen.getByRole("dialog",{name:"Sign out User?"}));
 expect(dialog.queryByLabelText("Confirm your password")).not.toBeInTheDocument();
 await userEvent.click(dialog.getByRole("checkbox",{name:"Also end the offline access of Ledgerline and Till"}));
 await userEvent.type(dialog.getByLabelText("Confirm your password"),"secret");
 await userEvent.click(dialog.getByRole("button",{name:"Sign out"}));
 await waitFor(()=>expect(vi.mocked(api.endSession).mock.calls).toEqual([["op-sessions","session-1",true,{password:"secret",revokeOffline:true}]]));
});
it("signs someone out everywhere, or out of one app",async()=>{
 show({...row,userId:"tomas",userName:"Tomas"}); // not the administrator, who would have to sign in again
 setup("/activity/sessions");await press("Sign out everywhere");
 let dialog = within(screen.getByRole("dialog",{name:"Sign out Tomas everywhere?"}));
 await userEvent.type(dialog.getByLabelText("Confirm your password"),"secret");
 await userEvent.click(dialog.getByRole("button",{name:"Sign out everywhere"}));
 await waitFor(()=>expect(api.endUserSessions).toHaveBeenCalledWith("tomas","secret",false));
 await waitFor(()=>expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
 await press("Sign out",1);
 dialog = within(screen.getByRole("dialog",{name:"Sign Tomas out of Ledgerline?"}));
 expect(dialog.getByText(/Tomas stays signed in to this server/)).toBeInTheDocument();
 await userEvent.click(dialog.getByRole("button",{name:"Sign out"}));
 await waitFor(()=>expect(api.endSession).toHaveBeenCalledWith("app-sessions","app-1",true,{password:"",revokeOffline:false}));
});
it("requires the password to sign out everywhere, and leaves offline access alone unless asked",async()=>{
 setup();await userEvent.click(await screen.findByRole("button",{name:"Sign out everywhere"}));
 expect(screen.getByLabelText("Confirm your password")).toBeRequired();expect(screen.getByRole("checkbox")).not.toBeChecked();
 await userEvent.click(screen.getByRole("button",{name:"Cancel"}));expect(api.endSession).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:"Sign out other browsers"}));
 await userEvent.type(screen.getByLabelText("Confirm your password"),"secret");
 await userEvent.click(screen.getByRole("button",{name:"Sign out others"}));
 await waitFor(()=>expect(vi.mocked(api.endSession).mock.calls).toEqual([["op-sessions","",false,{password:"secret",revokeOffline:false,scope:"other"}]]));
});
it("lets people end the access of an app that outlasts their session",async()=>{
 show({...ended,endedBy:{kind:"administrator"},apps:[endedApp("Ledgerline",[{status:"acknowledged"}],{offlineUntil:"2026-02-01T12:00:00Z"})]});
 setup();
 expect((await apps())[0]).toContain(`Told, and confirmedKeeps offline access until ${new Date("2026-02-01T12:00:00Z").toLocaleDateString()}`);
 expect((await card()).queryByRole("button",{name:"Sign out"})).not.toBeInTheDocument();
 await press("End access");
 const dialog = within(screen.getByRole("dialog",{name:"End the access of Ledgerline?"}));
 await userEvent.type(dialog.getByLabelText("Confirm your password"),"secret");
 await userEvent.click(dialog.getByRole("button",{name:"End access"}));
 expect(await screen.findByText("Access ended.")).toBeInTheDocument();
 expect(api.revokeAppAccess).toHaveBeenCalledWith("ledgerline","secret");
});
it("keeps failures visible and does not report success",async()=>{
 vi.mocked(api.endSession).mockRejectedValue(new Error("Session changed"));setup();await press("Sign out");
 await userEvent.click(within(screen.getByRole("dialog")).getByRole("button",{name:"Sign out"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("Session changed");expect(screen.queryByText("Signed out.")).not.toBeInTheDocument();
});
it("searches while typing, and keeps what was typed in the address",async()=>{
 const {history} = setup("/activity/sessions?status=active&page=3");
 await waitFor(()=>expect(api.sessions).toHaveBeenLastCalledWith(true,{q:"",status:"active",page:3},expect.any(AbortSignal)));
 await userEvent.type(await screen.findByLabelText("Search sessions"),"tomas ");
 await waitFor(()=>expect(history.location.search).toBe("?q=tomas&status=active"));
 expect(screen.getByLabelText("Search sessions")).toHaveValue("tomas ");
 await waitFor(()=>expect(api.sessions).toHaveBeenLastCalledWith(true,{q:"tomas",status:"active",page:1},expect.any(AbortSignal)));
 await userEvent.selectOptions(screen.getByLabelText("State"),"An app could not be told");
 await waitFor(()=>expect(history.location.href).toBe("/activity/sessions?q=tomas&status=failed"));
});
it("says from where a browser was last seen, and leads administrators to its history",async()=>{
 show({...row,address:"192.0.2.7"});
 setup("/activity/sessions");
 const session = await card();
 expect(session.getByText(/last seen/)).toHaveTextContent("from 192.0.2.7. Ends");
 expect(session.getByText("Last IP address").nextSibling).toHaveTextContent("192.0.2.7");
 expect(session.getByRole("link",{name:"Entries in the audit log"})).toHaveAttribute("href","/audit?q=session-1");
});
it("shows people the address of their own browser, without links they cannot open",async()=>{
 show({...row,address:"192.0.2.7"});
 setup();
 const session = await card();
 expect(session.getByText(/last seen/)).toHaveTextContent("from 192.0.2.7.");
 expect(session.queryByRole("link")).not.toBeInTheDocument();
});
it("leads administrators to the audit log for a session that is gone",async()=>{
 show();
 setup("/activity/sessions?q=gone-id");
 expect(await screen.findByText(/^Nothing matches\./)).toHaveTextContent("Nothing matches. The audit log goes back further.");
 expect(within(screen.getByText(/^Nothing matches\./)).getByRole("link",{name:"audit log"})).toHaveAttribute("href","/audit?q=gone-id");
 await userEvent.clear(screen.getByLabelText("Search sessions"));
 expect(await screen.findByText("Nobody has signed in yet.")).toBeInTheDocument();
});
it("does not send people to the audit log",async()=>{
 show();
 setup("/sessions?q=gone-id");
 expect((await screen.findByText(/^Nothing matches\./)).textContent).toBe("Nothing matches.");
});
it.each(["op-sessions","app-sessions","logout-events"])("sends the old address /activity/%s to the sessions, with its filters",async(path)=>{
 const {history} = setup(`/activity/${path}?q=tomas&status=failed&page=2`);
 await waitFor(()=>expect(api.sessions).toHaveBeenLastCalledWith(true,{q:"tomas",status:"failed",page:1},expect.any(AbortSignal)));
 expect(await screen.findByRole("heading",{level:1,name:"Sessions"})).toBeInTheDocument();
 expect(history.location.href).toBe("/activity/sessions?q=tomas&status=failed");
});
it("says in one place who ended a session, what each app was told, and what stays",async()=>{
 show({...ended,apps:[
  endedApp("Harbour Wiki",[{status:"acknowledged"},{channel:"frontchannel",status:"browser_unavailable"}]),
  endedApp("Ledgerline",[{status:"failed",attempts:2,errorCode:"http_error",httpStatus:404,canRetry:true,history:[{at:"2026-01-01T10:00:00Z",errorCode:"delivery_unavailable"},{at:"2026-01-01T10:01:00Z",errorCode:"http_error",httpStatus:404}]},{channel:"frontchannel",status:"browser_unavailable"}],{offlineUntil:"2026-02-01T12:00:00Z",accessId:"access-1"}),
  endedApp("Till",[{channel:"none",status:"unsupported"}],{endedAt:"2026-01-01T09:00:00Z",reason:"access_revoked",endedBy:{kind:"user"}}),
 ]});
 setup("/activity/sessions");
 const session = await card();
 expect(session.getByRole("heading")).toHaveTextContent("UserFirefox on Windowssigned out");
 expect(session.getByText(/^Signed out by/)).toHaveTextContent("Signed out by Ines Admin on");
 expect(session.getByRole("link",{name:"Ines Admin"})).toHaveAttribute("href","/users/ines");
 const [wiki, ledgerline, till] = await apps();
 expect(wiki).toBe("Harbour WikiTold, and confirmed"); // so the other way does not matter
 expect(ledgerline).toContain("From this server: could not be told. The app answered with an error (HTTP 404), 2 attempts.");
 expect(ledgerline).toContain("Through the browser: not asked, needs their browser");
 expect(ledgerline).toContain("Keeps offline access until");
 expect(session.getByRole("link",{name:/offline access until/})).toHaveAttribute("href","/activity/access?id=access-1");
 expect(till).toMatch(/^TillAccess withdrawn by a deleted user on .*Has no way to be told$/); // ended on its own
 expect(session.getByText(/The app could not be reached/)).toBeInTheDocument(); // the first attempt, under Details
 await userEvent.click(session.getByRole("button",{name:"Try again"}));
 expect(await screen.findByText("Telling the app again.")).toBeInTheDocument();
 expect(vi.mocked(api.endSession).mock.calls).toEqual([["logout-events","Ledgerline-0",true]]);
});
it("does not tell people which administrator signed them out",async()=>{
 show({...ended,endedBy:{kind:"administrator"}});setup();
 expect(await screen.findByText(/^Signed out by/)).toHaveTextContent("Signed out by an administrator on");
 expect(screen.queryByRole("button",{name:"Try again"})).not.toBeInTheDocument();
});
