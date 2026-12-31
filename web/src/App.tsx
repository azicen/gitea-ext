import { AdminPage } from "./features/admin/AdminPage";
import { DagView } from "./features/dag/DagView";

export function App() {
  const admin = /\/admin\/?$/.test(location.pathname) || new URLSearchParams(location.search).get("page") === "admin";
  return admin ? <AdminPage /> : <DagView />;
}
