import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, type User } from "./lib/api";
import type { SessionRecord } from "./lib/sessions";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const user: User = { id: "user", name: "User", email: "user@example.com", role: "user", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
const row: SessionRecord = {id:"session-1",kind:"op-sessions",userId:"user",userName:"User",opSessionId:"session-1",status:"active",current:false,createdAt:"2026-01-01",lastSeenAt:"2026-01-01",expiresAt:"2026-01-02",endedAt:"0001-01-01",appCount:2,deliveryStatuses:[]};
const show = (...records: SessionRecord[]) => vi.mocked(api.sessionActivity).mockResolvedValue({records,total:records.length,page:1,pageSize:10});
beforeEach(() => {
 HTMLDialogElement.prototype.showModal = function(){this.setAttribute("open","");};
 HTMLDialogElement.prototype.close = function(){this.removeAttribute("open");};
 vi.spyOn(api,"sessionActivity"); show(row);
 vi.spyOn(api,"endSession").mockResolvedValue({localOutcome:"ended",deliveryStatus:"pending_or_unconfirmed"});
});
function setup(path = "/sessions") {
 vi.spyOn(api,"session").mockResolvedValue({user:{...user,role:path === "/sessions" ? "user" : "admin"},csrfToken:"csrf",expiresAt:new Date(Date.now()+3600000).toISOString()});
 const testRouter = createRouter({routeTree:router.routeTree,history:createMemoryHistory({initialEntries:[path]})});
 render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}})}><ToastProvider><AuthProvider><RouterProvider router={testRouter}/></AuthProvider></ToastProvider></QueryClientProvider>);
 return testRouter;
}
const signOut = async () => userEvent.click(await within(await screen.findByRole("table")).findByRole("button",{name:"Sign out"}));
it("requires confirmation, reports pending delivery, and preserves other sessions",async()=>{
 setup();await signOut();
 expect(api.endSession).not.toHaveBeenCalled();expect(screen.getByRole("dialog",{name:"Confirm session action"})).toHaveTextContent("this provider session");
 await userEvent.click(screen.getByRole("button",{name:"Confirm"}));
 expect(await screen.findByText(/notifications may be pending/)).toBeInTheDocument();
 expect(api.endSession).toHaveBeenCalledWith("op-sessions","session-1",false,{password:"",scope:undefined,revokeOffline:false});
});
it("requires password for all-session action and does not default to revoking offline access",async()=>{
 setup();await userEvent.click(await screen.findByRole("button",{name:"Sign out all sessions"}));
 expect(screen.getByLabelText("Confirm your password")).toBeRequired();expect(screen.getByRole("checkbox")).not.toBeChecked();
 await userEvent.click(screen.getByRole("button",{name:"Cancel"}));expect(api.endSession).not.toHaveBeenCalled();
});
it("keeps failures visible and does not report success",async()=>{
 vi.mocked(api.endSession).mockRejectedValue(new Error("Session changed"));setup();await signOut();await userEvent.click(screen.getByRole("button",{name:"Confirm"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("Session changed");expect(screen.queryByText(/notifications may be pending/)).not.toBeInTheDocument();
});
it.each([["/sessions",false],["/activity/op-sessions",true]] as const)("on %s, opens the apps of one session, and Back returns to the sessions",async(path,admin)=>{
 const {history} = setup(path);await userEvent.click(await screen.findByRole("button",{name:"View apps"}));
 await waitFor(()=>expect(api.sessionActivity).toHaveBeenLastCalledWith("app-sessions",admin,{q:"session-1",status:"",page:1},expect.any(AbortSignal)));
 expect(await screen.findByLabelText("Search")).toHaveValue("session-1");
 act(()=>history.back());
 await waitFor(()=>expect(screen.getByLabelText("Search")).toHaveValue(""));
 expect(screen.getByRole("button",{name:"View apps"})).toBeInTheDocument();
});
it("searches while typing, and keeps what was typed in the address",async()=>{
 const {history,state} = setup("/activity/op-sessions?status=active&page=3");
 await waitFor(()=>expect(api.sessionActivity).toHaveBeenLastCalledWith("op-sessions",true,{q:"",status:"active",page:3},expect.any(AbortSignal)));
 await userEvent.type(await screen.findByLabelText("Search"),"tomas ");
 await waitFor(()=>expect(history.location.search).toBe("?q=tomas&status=active"));
 expect(screen.getByLabelText("Search")).toHaveValue("tomas ");
 await waitFor(()=>expect(api.sessionActivity).toHaveBeenLastCalledWith("op-sessions",true,{q:"tomas",status:"active",page:1},expect.any(AbortSignal)));
 await userEvent.selectOptions(screen.getByLabelText("Status"),"ended");
 await waitFor(()=>expect(history.location.search).toBe("?q=tomas&status=ended"));
 expect(state.location.pathname).toBe("/activity/op-sessions");
});
it("says in plain words which browser it was, who ended the session and what each app was told",async()=>{
 const by = {kind:"user",id:"ines",name:"Ines Admin"} as const;
 show({...row,status:"ended",reason:"admin_logout",endedBy:by,device:"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0"});
 setup("/activity/op-sessions");
 const table = within(await screen.findByRole("table"));
 expect(table.getByText("Firefox on Windows")).toBeInTheDocument();
 expect(table.getByText(/Signed out by/)).toHaveTextContent("Signed out by Ines Admin");
 expect(table.getByRole("link",{name:"Ines Admin"})).toHaveAttribute("href","/users/ines");
 show({...row,id:"app-1",kind:"app-sessions",clientName:"Ledgerline",status:"ended",reason:"account_switch",endedBy:by,deliveryStatuses:["backchannel: pending","frontchannel: browser_unavailable"]},
  {...row,id:"app-2",kind:"app-sessions",clientName:"Harbour Wiki",status:"ended",reason:"access_revoked",endedBy:{kind:"user"},deliveryStatuses:["none: unsupported"]});
 await userEvent.click(screen.getByRole("button",{name:"View apps"}));
 const [, ledgerline, wiki] = await screen.findAllByRole("row");
 await waitFor(()=>expect(ledgerline).toHaveTextContent("Ledgerline"));
 expect(ledgerline).toHaveTextContent("Ines Admin signed in there instead");
 expect(ledgerline).toHaveTextContent("From this server: not told yet, still trying");
 expect(ledgerline).toHaveTextContent("Through the browser: not asked, needs their browser");
 expect(wiki).toHaveTextContent("Access withdrawn by a deleted user");
 expect(wiki).toHaveTextContent("has no way to be told");
});
it("explains why an app could not be told",async()=>{
 show({...row,id:"event",kind:"logout-events",clientName:"Ledgerline",status:"failed",reason:"browser_logout",endedBy:{kind:"self"},channel:"backchannel",attempts:2,errorCode:"http_error",httpStatus:404,history:[{at:"2026-01-01T10:00:00Z",errorCode:"delivery_unavailable"},{at:"2026-01-01T10:01:00Z",errorCode:"http_error",httpStatus:404}]},
  {...row,id:"op-event",kind:"logout-events",status:"ended",reason:"expired",endedBy:{kind:"server"},channel:"local"});
 setup("/activity/logout-events");
 const [, event, own] = await screen.findAllByRole("row");
 expect(event).toHaveTextContent("could not be told");
 expect(event).toHaveTextContent("From this server, 2 attempts");
 expect(event).toHaveTextContent("The app answered with an error (HTTP 404)");
 expect(event).toHaveTextContent("The app could not be reached");
 expect(own).toHaveTextContent("This server");
 expect(own).toHaveTextContent("Reached its time limit");
 await userEvent.selectOptions(screen.getByLabelText("Status"),"has no way to be told");
 await waitFor(()=>expect(api.sessionActivity).toHaveBeenLastCalledWith("logout-events",true,{q:"",status:"unsupported",page:1},expect.any(AbortSignal)));
});
it("does not tell people which administrator signed them out",async()=>{
 show({...row,status:"ended",reason:"admin_logout",endedBy:{kind:"administrator"}});setup();
 expect(await screen.findByText(/Signed out by/)).toHaveTextContent("Signed out by an administrator");
});
