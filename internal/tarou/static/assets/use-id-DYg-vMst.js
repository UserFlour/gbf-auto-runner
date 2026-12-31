import{Ct as e,E as t,x as n}from"./runtime-core.esm-bundler-BBAuYXku.js";import{o as r}from"./install-B1clvDjm.js";import{S as i,l as a,u as o}from"./style-BXlVex9t.js";var s={prefix:Math.floor(Math.random()*1e4),current:0},c=Symbol(`elIdInjection`),l=()=>n()?t(c,s):s,u=t=>{let n=l();!o&&n===s&&i(`IdInjection`,`Looks like you are using server rendering, you must provide a id provider to ensure the hydration process to be succeed
usage: app.provide(ID_INJECTION_KEY, {
  prefix: number,
  current: number,
})`);let c=r();return a(()=>e(t)||`${c.value}-id-${n.prefix}-${n.current++}`)};export{l as n,u as t};
//# sourceMappingURL=use-id-DYg-vMst.js.map