package identity

import "time"

func (s *fileState) OAuthPolicy(id string) OAuthPolicy { return clonePolicy(s.PolicyMap[id]) }
func (s *fileState) SaveOAuthPolicy(id string, p OAuthPolicy) {
	s.ReplaceOAuthPolicy(id, p)
	s.invalidateClientGrants(id)
}
func (s *fileState) ReplaceOAuthPolicy(id string, p OAuthPolicy) {
	if s.PolicyMap == nil {
		s.PolicyMap = map[string]OAuthPolicy{}
	}
	s.PolicyMap[id] = clonePolicy(p)
}
func (s *fileState) OAuthAccess(id string) OAuthAccess { return cloneAccess(s.UserOAuthAccess[id]) }
func (s *fileState) ReplaceOAuthAccess(id string, a OAuthAccess) {
	if s.UserOAuthAccess == nil {
		s.UserOAuthAccess = map[string]OAuthAccess{}
	}
	s.UserOAuthAccess[id] = cloneAccess(a)
}
func (s *fileState) OAuthPolicies() map[string]OAuthPolicy {
	out := map[string]OAuthPolicy{}
	for id, p := range s.PolicyMap {
		out[id] = clonePolicy(p)
	}
	return out
}
func (s *fileState) OAuthAccesses() map[string]OAuthAccess {
	out := map[string]OAuthAccess{}
	for id, a := range s.UserOAuthAccess {
		out[id] = cloneAccess(a)
	}
	return out
}
func (s *fileState) OAuthResources() []StoredResource {
	out := []StoredResource{}
	for _, r := range s.ResourcesMap {
		r.Resource = cloneResource(r.Resource)
		out = append(out, r)
	}
	return out
}
func (s *fileState) SaveOAuthResource(r StoredResource) {
	if s.ResourcesMap == nil {
		s.ResourcesMap = map[string]StoredResource{}
	}
	r.Resource = cloneResource(r.Resource)
	s.ResourcesMap[r.ID] = r
}
func (s *fileState) DeleteOAuthResource(id string) { delete(s.ResourcesMap, id) }
func (s *fileState) SaveOAuthAccess(id string, a OAuthAccess) {
	s.ReplaceOAuthAccess(id, a)
	for _, v := range s.AppSessions {
		if v.UserID == id {
			s.EndAppSession(v.ID, "security", "access_policy_changed", time.Now().UTC())
		}
	}
	s.RevokeAccessTokensForUser(id, Ending{time.Now().UTC(), "security", "access_policy_changed"})
}
func (s *fileState) RefreshFamily(id string) (RefreshFamily, error) {
	f, ok := s.RefreshFamilies[id]
	if !ok {
		return f, ErrNotFound
	}
	return cloneFamily(f), nil
}
func (s *fileState) RefreshToken(hash string) (RefreshToken, error) {
	t, ok := s.RefreshTokens[hash]
	if !ok {
		return t, ErrNotFound
	}
	return cloneRefresh(t), nil
}
func (s *fileState) ListRefreshFamilies() []RefreshFamily {
	out := []RefreshFamily{}
	for _, f := range s.RefreshFamilies {
		out = append(out, cloneFamily(f))
	}
	return out
}
func (s *fileState) ListRefreshTokens() []RefreshToken {
	out := []RefreshToken{}
	for _, r := range s.RefreshTokens {
		out = append(out, cloneRefresh(r))
	}
	return out
}
func (s *fileState) SaveRefreshFamily(f RefreshFamily) {
	if s.RefreshFamilies == nil {
		s.RefreshFamilies = map[string]RefreshFamily{}
	}
	s.RefreshFamilies[f.ID] = cloneFamily(f)
}
func (s *fileState) SaveRefreshToken(t RefreshToken) {
	if s.RefreshTokens == nil {
		s.RefreshTokens = map[string]RefreshToken{}
	}
	s.RefreshTokens[t.Hash] = cloneRefresh(t)
}
func (s *fileState) RevokeRefreshFamily(id string, end Ending) {
	f, ok := s.RefreshFamilies[id]
	if !ok {
		return
	}
	end.revoke(&f.Revoked, &f.Ended)
	s.RefreshFamilies[id] = f
	for h, t := range s.AccessTokens {
		if t.FamilyID == id {
			end.revoke(&t.Revoked, &t.Ended)
			s.AccessTokens[h] = t
		}
	}
}
