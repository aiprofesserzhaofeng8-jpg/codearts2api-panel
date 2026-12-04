import { api } from '../api/client';
import { toast } from '../shared/dom';
import { expireSession, setPrincipal } from './authentication';
// Native administrator controls consume the common role session.
export const sessionState = { adminAuthenticated: false };
export function clearStoredPw() {
    try { localStorage.removeItem("codearts2api_pw"); sessionStorage.removeItem("codearts2api_pw"); } catch {}
}
export function showAdminLogin() {
    sessionState.adminAuthenticated = false;
    expireSession();
}
// Reauthenticate after the administrator explicitly changes their password.
export async function adminLogin(password) {
    const result = await api("/auth/login", { method: "POST", body: { username: "admin", password } });
    setPrincipal(result.user);
    sessionState.adminAuthenticated = result.user.role === "admin";
}
export async function logoutAdmin() {
    try {
        await api("/auth/logout", { method: "POST" });
        showAdminLogin();
    } catch (error) {
        toast(error.message);
    }
}
export function mountSession() {
    sessionState.adminAuthenticated = true;
    clearStoredPw();
}
