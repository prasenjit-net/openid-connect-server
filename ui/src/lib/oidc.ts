export interface ScopeInfo {
  scope: string;
  description: string;
}

export interface TransactionView {
  status: "complete" | "consent_required" | "error";
  redirectTo?: string;
  responseMode?: "query" | "form_post";
  formAction?: string;
  clientId?: string;
  clientName?: string;
  selfRegistered?: boolean;
  returnTo?: string;
  scopes?: ScopeInfo[];
  message?: string;
}
