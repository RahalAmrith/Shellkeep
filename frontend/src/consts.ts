export const COLORS = ["#5b8cff", "#3ecf8e", "#f5a524", "#ef5b6b", "#b07bff", "#2bc4d9", "#ff7ab6", "#9bd13a", "#ff8a4c", "#6c7cff", "#17b897", "#c08a4f"];
export const fmtSize = (n: number) => (n < 1024 ? n + " B" : n < 1048576 ? (n / 1024).toFixed(1) + " KB" : n < 1073741824 ? (n / 1048576).toFixed(1) + " MB" : (n / 1073741824).toFixed(2) + " GB");
export const fmtDate = (s: number) => (s ? new Date(s * 1000).toLocaleString(undefined, { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" }) : "");
