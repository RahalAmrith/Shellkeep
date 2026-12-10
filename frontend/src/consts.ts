export const COLORS = ["#5b8cff", "#3ecf8e", "#f5a524", "#ef5b6b", "#b07bff", "#2bc4d9", "#ff7ab6", "#9bd13a", "#ff8a4c", "#6c7cff", "#17b897", "#c08a4f"];
export const fmtSize = (n: number) => (n < 1024 ? n + " B" : n < 1048576 ? (n / 1024).toFixed(1) + " KB" : n < 1073741824 ? (n / 1048576).toFixed(1) + " MB" : (n / 1073741824).toFixed(2) + " GB");
export const fmtDate = (s: number) => (s ? new Date(s * 1000).toLocaleString(undefined, { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" }) : "");
export const fmtAge = (createdAt: number) => {
  if (!createdAt) return "";
  const sec = Math.max(0, Date.now() / 1000 - createdAt);
  if (sec < 60) return Math.floor(sec) + "s";
  if (sec < 3600) return Math.floor(sec / 60) + "m";
  if (sec < 86400) return Math.floor(sec / 3600) + "h";
  const d = Math.floor(sec / 86400);
  return d < 365 ? d + "d" : (d / 365).toFixed(1) + "y";
};
