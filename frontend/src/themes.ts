import type { ITheme } from "@xterm/xterm";
const mk = (bg: string, fg: string, cur: string, sel: string, a: string[]): ITheme => ({
  background: bg, foreground: fg, cursor: cur, cursorAccent: bg, selectionBackground: sel,
  black: a[0], red: a[1], green: a[2], yellow: a[3], blue: a[4], magenta: a[5], cyan: a[6], white: a[7],
  brightBlack: a[8], brightRed: a[9], brightGreen: a[10], brightYellow: a[11], brightBlue: a[12], brightMagenta: a[13], brightCyan: a[14], brightWhite: a[15],
});
export const SCHEMES: Record<string, { name: string; dark: boolean; t: ITheme }> = {
  "app-dark": { name: "Shellkeep Dark", dark: true, t: mk("#0d0f16", "#d8dcf0", "#5b8cff", "#2c3a6b", ["#2a2f44", "#ef5b6b", "#3ecf8e", "#f5a524", "#5b8cff", "#b07bff", "#2bc4d9", "#d8dcf0", "#5b6280", "#ff7f8d", "#6ee7a8", "#ffc15e", "#86a9ff", "#c9a0ff", "#6fdcec", "#ffffff"]) },
  "app-light": { name: "Shellkeep Light", dark: false, t: mk("#fbfbfe", "#1a1d2b", "#3d6df2", "#cfdcff", ["#1a1d2b", "#c9303f", "#0f9d6b", "#b07a00", "#3d6df2", "#8b4fd6", "#0e8fa5", "#aeb3c8", "#5b6280", "#e5484d", "#12b886", "#d99100", "#5b8cff", "#a073e8", "#17a8c0", "#ffffff"]) },
  "solarized-dark": { name: "Solarized Dark", dark: true, t: mk("#002b36", "#93a1a1", "#93a1a1", "#073642", ["#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198", "#eee8d5", "#586e75", "#cb4b16", "#586e75", "#657b83", "#839496", "#6c71c4", "#93a1a1", "#fdf6e3"]) },
  "solarized-light": { name: "Solarized Light", dark: false, t: mk("#fdf6e3", "#586e75", "#586e75", "#eee8d5", ["#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198", "#eee8d5", "#002b36", "#cb4b16", "#586e75", "#657b83", "#839496", "#6c71c4", "#93a1a1", "#fdf6e3"]) },
  dracula: { name: "Dracula", dark: true, t: mk("#282a36", "#f8f8f2", "#f8f8f2", "#44475a", ["#21222c", "#ff5555", "#50fa7b", "#f1fa8c", "#bd93f9", "#ff79c6", "#8be9fd", "#f8f8f2", "#6272a4", "#ff6e6e", "#69ff94", "#ffffa5", "#d6acff", "#ff92df", "#a4ffff", "#ffffff"]) },
  nord: { name: "Nord", dark: true, t: mk("#2e3440", "#d8dee9", "#d8dee9", "#434c5e", ["#3b4252", "#bf616a", "#a3be8c", "#ebcb8b", "#81a1c1", "#b48ead", "#88c0d0", "#e5e9f0", "#4c566a", "#bf616a", "#a3be8c", "#ebcb8b", "#81a1c1", "#b48ead", "#8fbcbb", "#eceff4"]) },
  "one-dark": { name: "One Dark", dark: true, t: mk("#282c34", "#abb2bf", "#528bff", "#3e4451", ["#282c34", "#e06c75", "#98c379", "#e5c07b", "#61afef", "#c678dd", "#56b6c2", "#abb2bf", "#5c6370", "#e06c75", "#98c379", "#e5c07b", "#61afef", "#c678dd", "#56b6c2", "#ffffff"]) },
  monokai: { name: "Monokai", dark: true, t: mk("#272822", "#f8f8f2", "#f8f8f0", "#49483e", ["#272822", "#f92672", "#a6e22e", "#f4bf75", "#66d9ef", "#ae81ff", "#a1efe4", "#f8f8f2", "#75715e", "#f92672", "#a6e22e", "#f4bf75", "#66d9ef", "#ae81ff", "#a1efe4", "#f9f8f5"]) },
  "gruvbox-dark": { name: "Gruvbox Dark", dark: true, t: mk("#282828", "#ebdbb2", "#ebdbb2", "#504945", ["#282828", "#cc241d", "#98971a", "#d79921", "#458588", "#b16286", "#689d6a", "#a89984", "#928374", "#fb4934", "#b8bb26", "#fabd2f", "#83a598", "#d3869b", "#8ec07c", "#ebdbb2"]) },
  "tokyo-night": { name: "Tokyo Night", dark: true, t: mk("#1a1b26", "#c0caf5", "#c0caf5", "#33467c", ["#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6", "#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5"]) },
};
export const SCHEME_IDS = Object.keys(SCHEMES);
