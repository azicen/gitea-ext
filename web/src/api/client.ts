export function apiBase() {
  return location.pathname.replace(/\/(overview|dag|rulings|dispatches|runners|settings|admin)\/?$/, "").replace(/\/+$/, "") + "/";
}

export class ApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export async function apiRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(apiBase() + path.replace(/^\//, ""), { ...init, credentials: "same-origin" });
  if (!response.ok) {
    const data = await response.json().catch(() => null);
    throw new ApiError(response.status, data?.error || "请求失败 " + response.status);
  }
  if (response.status === 204) return undefined as T;
  return response.json();
}

export type Repository = {owner: string; repo: string};
export async function list<T>(path: string, filters: Record<string,string|number|undefined>) {
  const query = new URLSearchParams();
  for (const [key,value] of Object.entries(filters)) {
    if (value !== undefined && value !== "") query.set(key,String(value));
  }
  return (await apiRequest<{items:T[]}>(path+"?"+query)).items ?? [];
}

export function write<T>(path:string, data:unknown, method="POST") {
  return apiRequest<T>(path,{method,headers:{"Content-Type":"application/json"},body:JSON.stringify(data)});
}
