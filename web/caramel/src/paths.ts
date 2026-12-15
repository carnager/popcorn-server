const base = new URL(document.baseURI).pathname.replace(/\/$/, "");
export const appPath = (path: string) => base + path;
export const routePath = () => location.pathname.slice(base.length) || "/";
