import {mapError, tr, useLocale} from "./i18n.js";
import {PluginElement} from "/platform/ui/base.js";
import {css, html} from "/platform/ui/lit.js";
import {initCodeMap} from "./app.js";

const sessionEvent = "liteharness:session-changed";
const panelPlaceholder = () => `<div class="panel-empty">${tr("在代码地图中选择节点后，这里显示详情与源码。", "Select a node on the code map to see its details and source here.")}</div>`;

async function resource(path) {
  const response=await fetch(new URL(path, import.meta.url));
  if (!response.ok) throw new Error(tr("代码地图资源读取失败：", "Could not load code map resource: ")+path);
  return response.text();
}
let stylePromise;
function loadStyle(){
  return stylePromise ??= resource("style.css").catch(err => {
    stylePromise = null;
    throw err;
  });
}

// Keep one live inspector. Either slot can mount first, and the map can
// temporarily host the same element in a wider reading window.
const panelBridge = {
  host: null,
  panel: null,
  attach(host, owner) {
    this.owner = owner;
    this.host = host;
    if (!this.panel?.isConnected) this.restore();
  },
  detach(host) {
    if (this.host === host) { this.host = null; this.owner = null; }
  },
  focus() {
    this.owner?.dispatchEvent(new CustomEvent("la-activate-mount"));
  },
  mount(panel) {
    this.panel = panel;
    this.restore();
  },
  restore() {
    if (!this.host) { this.panel?.remove(); return; }
    if (this.panel) this.host.replaceChildren(this.panel);
    else this.host.innerHTML = panelPlaceholder();
  },
  unmount(panel) {
    if (this.panel !== panel) return;
    this.panel = null;
    this.restore();
  },
};

class CodeContextBoard extends PluginElement {
  setLocale(locale) {
    useLocale(locale);
    this.#map?.refreshLocale();
    this.requestUpdate();
  }

  static tabTitle = "代码地图";
  static tabOrder = 50;
  static properties = {
    location: {state:true}, data: {state:true}, loading: {state:true}, error: {state:true}, stale: {state:true}
  };
  static styles = css`
    :host{display:flex;flex-direction:column;height:100%;min-height:0;min-width:0;background:var(--la-bg);color:var(--la-text);font:13px/1.5 var(--la-font)}
    :host([hidden]){display:none!important}
    *{box-sizing:border-box}
    .frame{position:relative;flex:1;min-height:0;min-width:0;display:flex;flex-direction:column}
    .island{flex:1;min-height:0;min-width:0;display:flex}
    .state{flex:1;min-height:0;display:grid;place-items:center;padding:24px;color:var(--la-muted);text-align:center}
    .state-box{max-width:480px;display:grid;gap:12px;justify-items:center;justify-content:center}
    .state h3{margin:0;font-size:15px;font-weight:600;color:var(--la-text)}
    .state p{margin:0;font-size:12px;line-height:1.7;overflow-wrap:anywhere}
    .state .error{color:var(--la-danger)}
    .state .actions{display:flex;gap:8px;flex-wrap:wrap;justify-content:center}
    .state button{height:32px;padding:0 14px;border-radius:8px;border:1px solid var(--la-border);background:var(--la-panel);color:var(--la-text);font:500 12px var(--la-font);cursor:pointer}
    .state button.primary{border-color:transparent;background:var(--la-accent);color:#fff}
    .state button:hover{filter:brightness(.98)}
    .spinner{width:18px;height:18px;border-radius:50%;border:2px solid var(--la-border);border-top-color:var(--la-accent);animation:cc-spin .8s linear infinite}
    @keyframes cc-spin{to{transform:rotate(360deg)}}
    .stale-bar,.busy-bar,.notice{position:absolute;left:50%;bottom:14px;transform:translateX(-50%);z-index:8;display:flex;align-items:center;gap:10px;max-width:min(90%,520px);padding:8px 12px;border:1px solid var(--la-border);border-radius:10px;background:var(--la-panel);color:var(--la-muted);font-size:12px;box-shadow:var(--la-shadow)}
    .busy-bar .spinner{width:14px;height:14px}
    .stale-bar button,.notice button{flex:none;height:26px;padding:0 10px;border:0;border-radius:7px;background:var(--la-accent-soft);color:var(--la-accent-strong);font:500 12px var(--la-font);cursor:pointer}
    .notice{color:var(--la-danger)}
  `;

  #seq=0;
  #map;
  #assets;
  #fallback;
  #mountedData=null;
  // The shell inserts a component before it sets hidden on inactive tabs.
  // Only a tab-show event establishes that the user can see this map.
  #active=false;
  #activate=()=>{this.#active=true;this.#show()};
  #hide=()=>{this.#active=false};
  #session=(e)=>{
    const {workspace="",session_id="",model=""}=e.detail||{};
    const changed=workspace!==this.location?.workspace || session_id!==this.location?.session_id;
    this.location={workspace,session_id,model};
    if(!changed)return;
    this.#seq++;
    this.unmount();
    this.data=null;
    this.stale=false;
    this.error="";
    this.loading=false;
    if(workspace&&this.#visible())this.#show();
  };
  #settled=()=>{
    if(this.data) this.stale=true;
  };
  #show=()=>{
    if(!this.location?.workspace)return;
    if(!this.data||this.stale){ if(!this.loading) this.load(this.stale); return; }
    if(!this.#map&&this.#visible()) void this.updateComplete.then(()=>this.mountMap());
  };
  #visible(){return this.#active&&this.isConnected&&!this.hidden&&this.getClientRects().length>0}

  connectedCallback(){
    super.connectedCallback();
    this.addEventListener("liteharness:tab-show",this.#activate);
    this.addEventListener("liteharness:tab-hide",this.#hide);
    globalThis.addEventListener(sessionEvent,this.#session);
    globalThis.addEventListener("liteharness:turn-settled",this.#settled);
    globalThis.dispatchEvent(new CustomEvent("liteharness:session-request"));
    this.#fallback=setTimeout(async()=>{
      if(!this.location){
        try{
          const current=await this.bridge.call("workspace","current",{});
          if(!this.location&&this.isConnected)this.#session({detail:{workspace:current?.workspace?.path}});
        }catch(err){this.error=err}
      }
      if(this.#visible())this.#show();
    },0);
  }
  disconnectedCallback(){
    this.#active=false;
    this.removeEventListener("liteharness:tab-show",this.#activate);
    this.removeEventListener("liteharness:tab-hide",this.#hide);
    globalThis.removeEventListener(sessionEvent,this.#session);
    globalThis.removeEventListener("liteharness:turn-settled",this.#settled);
    clearTimeout(this.#fallback);
    this.#seq++;
    this.loading=false;
    this.unmount();
    this.#mountedData=null;
    super.disconnectedCallback();
  }
  resync(){globalThis.dispatchEvent(new CustomEvent("liteharness:session-request"));if(this.#visible())this.#show()}
  runCommand(command){if(command==="refresh")this.load(true,true)}

  async load(refresh=false,analyze=false){
    if(!this.location?.workspace||this.loading)return;
    const seq=++this.#seq;
    this.error="";
    this.loading=true;
    try{
      const {workspace,session_id}=this.location;
      const data=await this.bridge.call("code-context",analyze?"analyze":"snapshot",analyze?{workspace,session_id}:{workspace,session_id,refresh});
      if(seq!==this.#seq||!this.isConnected)return;
      this.data=data;
      this.stale=false;
      await this.updateComplete;
      if(seq!==this.#seq||!this.isConnected||this.data!==data)return;
      await this.mountMap();
    }catch(err){
      if(seq===this.#seq)this.error=err;
    }finally{if(seq===this.#seq)this.loading=false}
  }
  unmount(){
    this.#map?.dispose();
    this.#map=null;
    this.#mountedData=null;
    this.renderRoot?.querySelector(".island")?.shadowRoot?.replaceChildren();
  }
  async mountMap(){
    const data=this.data;
    if(!data)return;
    if(this.#mountedData===data && this.#map)return;
    const position=this.#map?.position();
    this.unmount();
    const seq=this.#seq;
    try{
      this.#assets??=Promise.all([resource("index.html"),loadStyle()]);
      const [template,cssText]=await this.#assets;
      if(seq!==this.#seq||!this.isConnected||this.data!==data)return;
      const island=this.renderRoot.querySelector(".island");
      if(!island)return;
      const root=island.shadowRoot||island.attachShadow({mode:"open"});
      // Only the plugin's packaged static template is parsed as HTML.
      root.innerHTML=template;
      const styles=document.createElement("style");
      styles.textContent=cssText;
      root.prepend(styles);
      const snapshot=data, location=this.location;
      this.#mountedData=data;
      this.#map=initCodeMap(root,snapshot,{
        position,
        sessionKey:location.session_id,
        theme:document.documentElement.dataset.theme,
        styleText:cssText,
        panel:panelBridge,
        send(text) {
          let error = tr("对话插件不可用，请复制提示词。", "Chat is unavailable. Copy the prompt instead.");
          globalThis.dispatchEvent(new CustomEvent("liteharness:session-send", {
            cancelable: true,
            detail: {text, workspace:location.workspace, sessionId:location.session_id,
              respond(message) { error = message; }},
          }));
          return error;
        },
        refresh:()=>this.load(true,true),
        copy:text=>navigator.clipboard.writeText(text),
        source:async({path,line,end,max_lines})=>{
          const result=await this.bridge.call("code-context","source",{
            workspace:location.workspace,session_id:location.session_id,
            revision:snapshot.revision,path,line,end,max_lines
          });
          if(snapshot!==this.data||!this.isConnected)throw new Error(tr("工作区已切换，请重新打开代码地图", "Workspace changed. Reopen the code map."));
          return result;
        },
        draft:async(ids)=>{
          const result=await this.bridge.call("code-context","draft",{
            workspace:location.workspace,session_id:location.session_id,
            model:this.location.model,revision:snapshot.revision,ids
          });
          if(snapshot!==this.data||!this.isConnected)throw new Error(tr("工作区已切换，请重新生成", "Workspace changed. Generate again."));
          return result.drafts;
        },
      });
    }catch(err){
      if(seq===this.#seq&&this.isConnected){
        this.#assets=null;
        this.data=null;
        this.error=err;
      }
    }
  }

  render(){
    if(!this.data){
      if(this.error){
        return html`<div class="state"><div class="state-box">
          <h3>${tr("代码地图加载失败", "Could not load the code map")}</h3>
          <p class="error" role="alert">${mapError(this.error)}</p>
          <div class="actions">
            <button class="primary" @click=${()=>this.load(true,true)} ?disabled=${this.loading}>${tr("重试", "Retry")}</button>
          </div>
        </div></div>`;
      }
      if(!this.location?.workspace){
        return html`<div class="state"><div class="state-box">
          <h3>${tr("代码地图", "Code map")}</h3>
          <p>${tr("请在会话侧栏选择工作区后查看代码结构。", "Select a workspace in the session sidebar to explore its code.")}</p>
        </div></div>`;
      }
      return html`<div class="state"><div class="state-box">
        <div class="spinner" aria-hidden="true"></div>
        <p>${tr("正在分析工作区…", "Analyzing workspace…")}</p>
      </div></div>`;
    }
    return html`
      <div class="frame">
        <div class="island"></div>
        ${this.loading&&this.data?html`<div class="busy-bar" role="status">
          <div class="spinner" aria-hidden="true"></div>
          <span>${tr("正在分析工作区…", "Analyzing workspace…")}</span>
        </div>`:""}
        ${this.stale&&!this.loading?html`<div class="stale-bar" role="status">
          <span>${tr("回合已结束，工作区代码可能有变化。", "The turn has ended. Workspace files may have changed.")}</span>
          <button @click=${()=>this.load(true,true)}>${tr("重新分析", "Analyze again")}</button>
        </div>`:""}
        ${this.error?html`<div class="notice" role="alert">
          <span>${mapError(this.error)}</span>
          <button @click=${()=>{this.error=""}}>${tr("关闭提示", "Dismiss")}</button>
        </div>`:""}
      </div>`;
  }
}

class CodeContextInspector extends PluginElement {
  setLocale(locale) {
    useLocale(locale);
    if (this.#app?.querySelector(".panel-empty")) this.#app.innerHTML = panelPlaceholder();
    this.requestUpdate();
  }

  static tabTitle = "代码详情";
  static tabOrder = 17;
  static styles = css`
    :host{display:flex;flex-direction:column;height:100%;min-height:0;min-width:0;background:var(--la-panel);color:var(--la-text);font:13px/1.5 var(--la-font)}
    :host([hidden]){display:none!important}
    *{box-sizing:border-box}
    .island{flex:1;min-height:0;min-width:0;display:flex}
  `;
  #seq=0;
  #onTheme=(e)=>{
    const app=this.#app;
    if(app)app.dataset.theme=(e.detail?.theme||document.documentElement.dataset.theme)==="dark"?"dark":"light";
  };
  #app=null;
  connectedCallback(){
    super.connectedCallback();
    globalThis.addEventListener("liteharness:theme-changed",this.#onTheme);
    void this.#setup();
  }
  disconnectedCallback(){
    globalThis.removeEventListener("liteharness:theme-changed",this.#onTheme);
    this.#seq++;
    panelBridge.detach(this.#app);
    this.#app=null;
    super.disconnectedCallback();
  }
  async #setup(){
    const seq=++this.#seq;
    await this.updateComplete;
    if(seq!==this.#seq||!this.isConnected)return;
    const island=this.renderRoot.querySelector(".island");
    if(!island)return;
    let cssText;
    try {
      cssText=await loadStyle();
    } catch {
      island.textContent=tr("详情样式加载失败，可在地图下方点击「详情」查看。", "Could not load the panel styles. Select Details below the map to read the source.");
      return;
    }
    if(seq!==this.#seq||!this.isConnected)return;
    const root=island.shadowRoot||island.attachShadow({mode:"open"});
    const theme=document.documentElement.dataset.theme==="dark"?"dark":"light";
    root.innerHTML=`<div class="app cc-inspector" data-theme="${theme}">${panelPlaceholder()}</div>`;
    const styles=document.createElement("style");
    styles.textContent=cssText;
    root.prepend(styles);
    this.#app=root.querySelector(".app");
    panelBridge.attach(this.#app, this);
  }
  render(){ return html`<div class="island"></div>`; }
}

if(!customElements.get("code-context-board"))customElements.define("code-context-board",CodeContextBoard);
if(!customElements.get("code-context-inspector"))customElements.define("code-context-inspector",CodeContextInspector);
