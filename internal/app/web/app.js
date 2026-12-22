const $=i=>document.getElementById(i),calm=matchMedia('(prefers-reduced-motion:reduce)').matches;
const URL_MCP=location.origin+'/mcp',KEEP='marketsmcp-last-on';

/* Opisy i ikony. Lista marketplace'ów zawsze pochodzi z serwera. */
const TAG='<path d="M4 4h12l13 13-12 12L4 16z"/><circle cx="10.5" cy="10.5" r="2"/>',CART='<path d="M3 5h4l4 16h14l4-12H9"/><circle cx="13" cy="27" r="2"/><circle cx="23" cy="27" r="2"/>',BOX='<path d="M4 10l12-6 12 6v13l-12 6-12-6zM4 10l12 6 12-6M16 16v13"/>';
const CAR='<path d="M4 21v-5l3-8h18l3 8v5zM4 16h24M7 21v4M25 21v4"/>';
const ICON={'proshop.pl':CART,'kamami.pl':CART,'thomann.pl':CART,'otomoto.pl':CAR,'otomoto.pl/czesci':CAR,'empik.com':CART,'amazon.pl':CART,'amazon.com':CART,'aliexpress.com':BOX};
const VIEWS=[
{id:'@search',n:'v.search',i:'<circle cx="14" cy="14" r="9"/><path d="M21 21l8 8"/>'},
{id:'@connect',n:'v.connect',i:'<path d="M12 20l8-8M9 15l-3 3a6 6 0 0 0 8 8l3-3M23 17l3-3a6 6 0 0 0-8-8l-3 3"/>'},
{id:'@logs',n:'v.logs',i:'<path d="M7 3h13l6 6v20H7zM12 13h9M12 18h9M12 23h5"/>'},
{id:'@settings',n:'v.settings',i:'<path d="M4 9h13M25 9h3M4 23h3M15 23h13"/><circle cx="21" cy="9" r="4"/><circle cx="11" cy="23" r="4"/>'}];

/* ===== języki: nowy to plik lang/xx.json i wpis tutaj ===== */
const LANGS={pl:'Polski',en:'English',de:'Deutsch',uk:'Українська'},LANGKEY='marketsmcp-lang';
let lang='en',L={};
const tr=(key,...a)=>(L[key]??key).replace(/\{(\d)\}/g,(_,n)=>a[n]??'');
const has=key=>key in L;
async function loadLang(code){
  const res=await fetch(`lang/${code}.json`);if(!res.ok)throw new Error('lang '+res.status);
  L=await res.json();lang=code;document.documentElement.lang=code;
  for(const e of document.querySelectorAll('[data-t]'))e.textContent=tr(e.dataset.t);
  for(const e of document.querySelectorAll('[data-label]'))e.setAttribute('aria-label',tr(e.dataset.label));
}
function firstLang(){
  let kept;try{kept=localStorage.getItem(LANGKEY)}catch{}
  return [kept,...navigator.languages.map(x=>x.split('-')[0])].find(x=>Object.hasOwn(LANGS,x))||'en';
}
function langSelect(sel){
  sel.replaceChildren(...Object.entries(LANGS).map(([v,n])=>el('option',{value:v,textContent:n,selected:v===lang})));
  sel.onchange=async()=>{const code=sel.value;try{await loadLang(code)}catch(e){sel.value=lang;return}
    try{localStorage.setItem(LANGKEY,code)}catch{}
    $('log1').textContent=tr('hero.start');if(S){build();go(view)}else langSelect($('login-lang'))};
  return sel;
}
/* Serwer pisze po angielsku, bo te same komunikaty czyta AI. Nieznane zostają bez zmian. */
const MESSAGES=[
[/([^;:]+?) answered with a bot check instead of the page\. It does this from time to time; try again later or use another marketplace/g,'m.challenge'],
[/(\S+) refused the request \(HTTP (\d+)\); it is blocking or rate limiting this server, so wait before trying again/g,'m.refused'],
[/(\S+) answered HTTP (\d+)/g,'m.http'],
[/(\S+) did not answer within (\d+) s/g,'m.slow'],
[/the page did not have the expected structure; the site has probably changed its layout and this provider needs an update/g,'m.format'],
[/([^;:]+?) does not know the location "(.*?)"; use a city name in the local language/g,'m.location'],
[/This marketplace cannot be filtered by location here.*/g,'m.nolocation'],
[/No title contains any word of the query\..*/g,'m.nomatch'],
[/Showing (\d+) of (\d+) listings on this page;.*/g,'m.showing'],
[/(\d+) listing\(s\) on this page were hidden by the operator's settings.*/g,'m.hidden'],
[/(\d+) product\(s\) on this page show no price here, usually because they are not sold to this server's country\./g,'m.noprice'],
[/They were left out because a price filter is set\./g,'m.nopricecut'],
[/Kleinanzeigen cannot sort by highest price.*/g,'m.kleinsort'],
[/AliExpress found few or no real matches.*/g,'m.alifill'],
[/Each price is the lowest among the product's variants.*/g,'m.aliprice'],
[/AliExpress cannot sort by date.*/g,'m.alisort'],
[/Empik does not let automated clients sort or filter.*/g,'m.empik'],
[/every marketplace is disabled; the operator can enable them in the web panel/g,'m.alloff'],
[/([^;:]+): price filters and price sorting cover this page only.*/g,'m.pageonly'],
[/the query is so general that the shop opened a category page.*?brand and model/g,'m.category'],
[/Otomoto may match only some of the words.*/g,'m.carmake'],
[/query must contain letters or digits/g,'m.words'],
[/min_price is greater than max_price/g,'m.range'],
[/^proxy: password$/g,'e.proxypass'],
[/^proxy: http:.*/g,'e.proxyaddr']];
const message=t=>MESSAGES.reduce((s,[re,key])=>s.replace(re,(_,...a)=>tr(key,...a)),t);

let S=null,view='@search',busy=false,seq=0,burst=0,showToken=false;

/* Tytuły ogłoszeń piszą obcy ludzie, więc tekst zawsze trafia do textContent. */
function el(tag,props={},...kids){const {data,...p}=props,e=Object.assign(document.createElement(tag),p);Object.assign(e.dataset,data);e.append(...kids);return e}
const field=(label,props,wide)=>el('label',{className:'f'+(wide?' wide':'')},label,el('input',props));

async function api(path,body){
  const r=await fetch('/api/'+path,body===undefined?{}:{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});
  const d=await r.json().catch(()=>({}));
  if(r.status===401&&path!=='login')locked();
  if(!r.ok)throw new Error(!d.error?tr('e.http',r.status):has('e.'+d.code)&&!d.error.startsWith('proxy: ')?tr('e.'+d.code,message(d.error)):message(d.error));
  return d;
}
const why=e=>e instanceof TypeError?tr('e.offline'):e.message;
async function run(btn,out,fn){btn.disabled=true;out.textContent='';try{await fn()}catch(e){out.textContent=why(e)}finally{btn.disabled=false}}
function locked(){S=null;showToken=false;seq++;busy=false;$('app').hidden=true;$('login').hidden=false;langSelect($('login-lang'));$('tool').replaceChildren();$('login-form').password.focus()}

const market=()=>S.marketplaces.find(m=>m.id===view),on=()=>S.marketplaces.filter(m=>m.enabled);
const nameOf=id=>S.marketplaces.find(m=>m.id===id)?.name||id;

async function refresh(){
  try{
    const old=S,fresh=await api('state');S=fresh;$('banner').textContent='';
    if(!old){$('login').hidden=true;$('app').hidden=false;build();go(view)}else if(busy)head();else{paintState();if(view==='@connect'&&old.token!==S.token)tool();if(view==='@logs')loadLogs()}
  }catch(e){if(S)$('banner').textContent=why(e);else if($('login').hidden){locked();$('login-form').querySelector('.err').textContent=e instanceof TypeError?why(e):''}}
}

/* ===== rysowanie ===== */
const arc=(k,n)=>{const s=360/n,p=d=>{const t=(d-90)*Math.PI/180;return (120+96*Math.cos(t)).toFixed(1)+' '+(120+96*Math.sin(t)).toFixed(1)};return `<path class="seg" d="M${p(k*s+4)}A96 96 0 0 1 ${p((k+1)*s-4)}"/>`};
function navButton(id,name,icon,dot){
  const b=el('button',{id:'t-'+id,data:{m:id}});
  b.innerHTML=`<svg viewBox="0 0 32 32" aria-hidden="true">${icon}</svg>`; /* stałe z tego pliku */
  b.append(name);if(dot)b.append(el('i'));return b;
}
function build(){
  $('segs').innerHTML=S.marketplaces.map((_,k)=>arc(k,S.marketplaces.length)).join('');
  $('nav').replaceChildren(...VIEWS.map(v=>navButton(v.id,tr(v.n),v.i)),el('hr'),...S.marketplaces.map(m=>navButton(m.id,m.name,ICON[m.id]||TAG,true)));
}
function head(){
  const all=S.marketplaces.length,n=on().length,req=S.marketplaces.reduce((a,m)=>a+m.requests,0),bad=S.marketplaces.reduce((a,m)=>a+m.errors,0),broken=on().find(m=>m.last_error);
  document.body.classList.toggle('on',n>0);
  [...$('segs').children].forEach((s,k)=>s.classList.toggle('lit',S.marketplaces[k].enabled));
  $('pct').textContent=n+'/'+all;
  $('ttl').textContent=busy?tr('hero.busy'):n===all?tr('hero.all'):n?tr('hero.some',n,all):tr('hero.none');
  $('pow').setAttribute('aria-label',n?tr('pow.off'):tr('pow.on'));
  $('bar').style.width=(req?(req-bad)/req*100:0)+'%';
  $('cnt').textContent=req?tr('hero.fetches',req-bad,req):tr('hero.nofetch');
  $('next').textContent=broken?tr('hero.problem',broken.name):tr('hero.connect');$('next').dataset.m=broken?broken.id:'@connect';
  for(const b of $('nav').querySelectorAll('button')){const m=S.marketplaces.find(x=>x.id===b.dataset.m);b.setAttribute('aria-current',b.dataset.m===view);if(m){b.classList.toggle('lit',m.enabled);b.title=m.enabled?tr('on'):tr('off')}}
}
const clock=t=>new Date(t).toLocaleTimeString(lang,{hour:'2-digit',minute:'2-digit'});
const who=x=>x==='panel'?tr('who.panel'):tr('who.ai');
function describe(tool,args){let a={};try{a=JSON.parse(args)||{}}catch{}
  return tool==='search_listings'?tr('do.search',a.query??'')+(a.marketplaces?.length?' '+tr('do.in',a.marketplaces.map(nameOf).join(', ')):''):tool==='get_listing'?tr('do.open',a.url||''):tr('do.list')}
function hist(){
  $('hist').replaceChildren(...S.calls.map(c=>el('li',{title:c.args},el('time',{textContent:clock(c.time)}),el('div',{},`${who(c.source)} ${describe(c.tool,c.args)} (${c.ms} ms)`,c.error?el('span',{className:'bad',textContent:message(c.error)}):''))));
  if(!S.calls.length)$('hist').append(el('li',{textContent:tr('journal.empty')}));
}
function uptime(){const m=Math.floor((Date.now()-new Date(S.started))/6e4);return m<60?tr('up.min',m):m<2880?tr('up.hour',Math.floor(m/60)):tr('up.day',Math.floor(m/1440))}
const country=c=>{try{return new Intl.DisplayNames([lang],{type:'region'}).of(c)}catch{return c}};
const CURRENCY={PL:'PLN',PT:'EUR',RO:'RON',BG:'EUR',UA:'UAH'};
const about=m=>m.id.startsWith('olx.')?tr('d.olx',country(m.country),CURRENCY[m.country]||'?'):has('d.'+m.id)?tr('d.'+m.id):'';
function side(){
  const m=market(),rows=m?[[tr('side.state'),m.last_error?tr('side.problem'):m.last_ok?tr('side.works'):tr('side.unused')],[tr('side.country'),country(m.country)],[tr('side.city'),m.supports_location?tr('yes'):tr('no')],[tr('side.requests'),m.requests],[tr('side.errors'),m.errors],...(m.requests?[[tr('side.lastms'),m.last_ms+' ms']]:[]),...(m.last_ok?[[tr('side.lastok'),clock(m.last_ok)]]:[])]
    :[[tr('side.up'),uptime()],[tr('side.cached'),S.cache_entries],[tr('side.version'),S.version]];
  $('side-title').textContent=m?tr('side.state'):tr('side.server');
  $('side').replaceChildren(...rows.map(([k,v])=>el('li',{},el('span',{textContent:k}),el('b',{textContent:v}))),...(m?.last_error?[el('li',{},el('p',{className:'err',textContent:message(m.last_error)}))]:[]));
}
function paintState(){
  head();hist();side();const m=market();$('tog').hidden=!m;
  if(m){$('tog').setAttribute('aria-checked',m.enabled);$('tog').setAttribute('aria-label',m.name);$('tog').firstChild.textContent=m.enabled?tr('on'):tr('off');const b=$('search-go');if(b){b.disabled=!m.enabled||b.dataset.run==='1';$('off-note').hidden=m.enabled}}
}
function go(id){
  view=id;if(!id.startsWith('@')&&!market())view='@search';
  const m=market(),v=VIEWS.find(x=>x.id===view);
  $('name').textContent=m?m.name:tr(v.n);$('why').textContent=m?about(m):tr(v.n+'.why');
  tool();paintState();
  const n=$('nav'),b=$('t-'+view);n.scrollTo({left:b.offsetLeft-n.offsetLeft-40,behavior:calm?'auto':'smooth'});
}

/* ===== narzędzia ===== */
function searchTool(m){
  const city=!m||m.supports_location,sort=el('select',{name:'sort'},...[['relevance',tr('s.relevance')],['date',tr('s.date')],['price_asc',tr('s.asc')],['price_desc',tr('s.desc')]].map(([v,t])=>el('option',{value:v,textContent:t})));
  const btn=el('button',{className:'btn',id:'search-go',textContent:tr('v.search')}),out=el('div',{id:'results',ariaLive:'polite'});
  const f=el('form',{},el('div',{className:'fields'},field(tr('s.query'),{name:'query',required:true,maxLength:100,placeholder:tr('s.example'),autocomplete:'off'},true),
    field(tr('s.min'),{name:'min_price',type:'number',min:0,step:'any'}),field(tr('s.max'),{name:'max_price',type:'number',min:0,step:'any'}),
    ...(city?[field(m?tr('s.city'):tr('s.cityolx'),{name:'location',maxLength:100})]:[]),el('label',{className:'f'},tr('s.sort'),sort)),
    el('div',{className:'row'},btn,el('p',{className:'note',id:'off-note',hidden:true,textContent:tr('s.off')})));
  f.onsubmit=async e=>{e.preventDefault();
    const d=new FormData(f),q={query:d.get('query'),sort:d.get('sort')};
    if(m)q.marketplaces=[m.id];if(d.get('location'))q.location=d.get('location');
    for(const k of ['min_price','max_price'])if(d.get(k))q[k]=Number(d.get(k));
    btn.disabled=true;btn.dataset.run='1';out.replaceChildren(el('p',{textContent:tr('s.busy')}));$('log1').textContent=tr('s.busy');
    try{const r=(await api('search',q)).results,n=r.reduce((a,x)=>a+x.listings.length,0);out.replaceChildren(...r.flatMap(results));burst=n?2:0;$('log1').textContent=tr('s.done',q.query,n)}
    catch(e){out.replaceChildren(el('p',{className:'err',textContent:why(e)}));$('log1').textContent=tr('s.failed')}
    finally{btn.dataset.run='';btn.disabled=false;refresh()}};
  return [f,out];
}
function results(r){
  return [el('h3',{textContent:`${nameOf(r.marketplace)}: ${!r.listings.length?tr('s.nothing'):r.total?tr('s.of',r.listings.length,r.total):r.listings.length}`}),
    ...(r.error?[el('p',{className:'err',textContent:message(r.error)})]:[]),...(r.notes||[]).map(n=>el('p',{className:'note',textContent:message(n)})),
    ...(r.listings.length?[el('ul',{className:'list'},...r.listings.map(l=>el('li',{},el('div',{},el('b',{},el('a',{href:l.url,target:'_blank',rel:'noopener noreferrer',textContent:l.title})),el('span',{textContent:[l.promoted?tr('s.ad'):'',l.location,l.seller].filter(Boolean).join(', ')})),el('div',{className:'price',textContent:l.price_text||tr('s.noprice')}))))]:[])];
}
const snippet=(kind,t)=>kind==='cli'?`claude mcp add --transport http markets ${URL_MCP} --header "Authorization: Bearer ${t}"`:JSON.stringify({mcpServers:{markets:{type:'http',url:URL_MCP,headers:{Authorization:'Bearer '+t}}}},null,2);
function connectTool(){
  const shown=showToken?S.token:tr('c.yours'),err=el('p',{className:'err',role:'alert'});
  const copy=(label,kind)=>{const b=el('button',{className:'btn',textContent:label});b.onclick=async()=>{const t=kind==='token'?S.token:snippet(kind,S.token);
    try{await navigator.clipboard.writeText(t);b.textContent=tr('c.copied');setTimeout(()=>{b.textContent=label},1800)}
    catch{showToken=true;tool();getSelection().selectAllChildren($('code-'+kind));$('log1').textContent=tr('c.manual')}};return b}; /* schowek działa tylko po HTTPS lub na localhost */
  const eye=el('button',{className:'btn alt',textContent:showToken?tr('c.hide'):tr('c.show')});eye.onclick=()=>{showToken=!showToken;tool()};
  const rot=el('button',{className:'btn alt',textContent:tr('c.rotate')});rot.onclick=()=>{if(confirm(tr('c.confirm')))run(rot,err,async()=>{await api('token/rotate',{});await refresh();$('log1').textContent=tr('c.rotated')})};
  const code=(kind,t)=>el('pre',{className:'code',id:'code-'+kind,textContent:t});
  return [el('h3',{textContent:tr('c.url')}),code('url',URL_MCP),el('h3',{textContent:tr('c.token')}),code('token',showToken?S.token:'•'.repeat(24)),el('div',{className:'row'},copy(tr('c.copytoken'),'token'),eye,rot),err,
    el('h3',{textContent:'Claude Code'}),code('cli',snippet('cli',shown)),el('div',{className:'row'},copy(tr('c.copycmd'),'cli')),
    el('h3',{textContent:tr('c.json')}),code('json',snippet('json',shown)),el('div',{className:'row'},copy(tr('c.copyjson'),'json'))];
}
const check=(label,name,checked)=>el('label',{className:'check'},el('input',{type:'checkbox',name,checked}),label);
const pick=(label,name,options,value)=>{const sel=el('select',{name},...options.map(([v,n])=>el('option',{value:v,textContent:n,selected:v===value})));return el('label',{className:'f wide'},label,sel)};
/* Wersja: serwer pyta GitHuba o najnowsze wydanie i pamięta odpowiedź przez kilka godzin. */
function versionBox(){
  const out=el('p',{className:'note',role:'status'}),err=el('p',{className:'err',role:'alert'}),btn=el('button',{className:'btn alt',type:'button',textContent:tr('u.check')});
  const link=el('a',{className:'btn',target:'_blank',rel:'noopener noreferrer',hidden:true});
  const check=fresh=>run(btn,err,async()=>{
    out.textContent=tr('u.checking');link.hidden=true;
    try{
      const u=await api('update',{fresh}),v=u.latest.replace(/^v/,'');
      out.textContent=u.status==='new'?tr('u.new',v):u.status==='dev'?tr('u.dev',v):tr('u.ok');
      link.textContent=tr('u.open',v);link.href=u.url;link.hidden=u.status==='ok';
    }catch(e){out.textContent='';throw e}});
  btn.onclick=()=>check(true);check(false);
  return [el('h3',{textContent:tr('side.version')}),el('p',{className:'ver',textContent:'marketsmcp '+S.version}),out,el('div',{className:'row'},link,btn),err];
}
function settingsTool(){
  const o=S.options;
  /* Każdy formularz zapisuje tylko swoje pola i ma własny komunikat. */
  const form=(title,kids,label,save,...extra)=>{
    const err=el('p',{className:'err',role:'alert'}),ok=el('p',{className:'ok',role:'status'}),btn=el('button',{className:'btn',textContent:label});
    const f=el('form',{},...kids,el('div',{className:'row'},btn,...extra),err,ok);
    f.act=(b,fn)=>{ok.textContent='';run(b,err,async()=>{const msg=await fn();ok.textContent=msg;$('log1').textContent=msg;await refresh()})};
    f.onsubmit=e=>{e.preventDefault();f.act(btn,()=>save(f))};
    return [el('h3',{textContent:title}),f];
  };
  const put=async body=>{await api('settings',body);return tr('saved')};
  const number=(label,name,min,max)=>field(label,{name,type:'number',min,max,required:true,value:o[name]});
  const side=(label,fn)=>{const b=el('button',{className:'btn alt',type:'button',textContent:label});b.onclick=()=>b.form.act(b,()=>fn(b.form));return b};
  return [
    el('h3',{textContent:tr('lang')}),el('label',{className:'f'},langSelect(el('select',{ariaLabel:tr('lang')}))),
    ...versionBox(),
    ...form(tr('v.search'),[el('div',{className:'fields'},number(tr('o.cache'),'cache_seconds',0,86400),number(tr('o.limit'),'default_limit',1,60),
        field(tr('o.exclude'),{name:'exclude_words',value:o.exclude_words.join(', '),placeholder:tr('o.exclude.example'),autocomplete:'off'},true)),check(tr('o.promoted'),'hide_promoted',o.hide_promoted)],
      tr('save'),f=>put({cache_seconds:Number(f.cache_seconds.value),default_limit:Number(f.default_limit.value),exclude_words:f.exclude_words.value.split(','),hide_promoted:f.hide_promoted.checked}),
      side(tr('o.clearcache'),async()=>{await api('cache/clear',{});return tr('o.cachecleared')})),
    ...form(tr('o.network'),[el('div',{className:'fields'},number(tr('o.delay'),'delay_millis',250,60000),number(tr('o.timeout'),'timeout_seconds',5,120),
        field(tr('o.proxy'),{name:'proxy',value:o.proxy,placeholder:'socks5://192.168.1.10:1080',autocomplete:'off',spellcheck:false},true)),el('p',{className:'note',textContent:tr('o.proxyhint')})],
      tr('save'),async f=>{const msg=await put({delay_millis:Number(f.delay_millis.value),timeout_seconds:Number(f.timeout_seconds.value),proxy:f.proxy.value});f.proxy.value=(await api('state')).options.proxy;return msg},
      side(tr('o.test'),async f=>{$('log1').textContent=tr('o.testing');try{return tr('o.testok',(await api('proxy/test',{proxy:f.proxy.value})).ms)}catch(e){$('log1').textContent='';throw e}})),
    ...form(tr('v.logs'),[pick(tr('o.level'),'log_level',[['debug',tr('o.debug')],['info',tr('o.info')],['warn',tr('o.warn')],['error',tr('o.error')],['off',tr('o.nolog')]],o.log_level),check(tr('o.file'),'log_file',o.log_file)],
      tr('save'),f=>put({log_level:f.log_level.value,log_file:f.log_file.checked})),
    ...form(tr('o.access'),[el('div',{className:'fields'},number(tr('o.session'),'session_hours',1,720)),el('p',{className:'note',textContent:tr('o.sessionhint')})],
      tr('save'),f=>put({session_hours:Number(f.session_hours.value)})),
    ...form(tr('login.password'),[el('div',{className:'fields'},field(tr('o.current'),{name:'cur',type:'password',autocomplete:'current-password',required:true}),field(tr('o.new'),{name:'neu',type:'password',autocomplete:'new-password',minLength:10,required:true}))],
      tr('o.change'),async f=>{await api('password',{current:f.cur.value,new:f.neu.value});f.reset();return tr('o.changed')})];
}

let logData={entries:[],file_error:''};
function logsTool(){
  const err=el('p',{className:'err',id:'log-err',role:'alert'}),count=el('p',{className:'note',id:'log-count'}),list=el('ul',{className:'list logs',id:'log-list'});
  const clr=el('button',{className:'btn alt',textContent:tr('l.clear')});
  clr.onclick=()=>{if(confirm(tr('l.confirm')))run(clr,err,async()=>{await api('logs/clear',{});await loadLogs();$('log1').textContent=tr('l.cleared')})};
  const lvl=el('select',{id:'log-level'},...[['0',tr('l.all')],['2',tr('l.warn')],['3',tr('l.error')]].map(([v,n])=>el('option',{value:v,textContent:n}))),find=field(tr('l.find'),{id:'log-find',type:'search',autocomplete:'off'});
  lvl.onchange=paintLogs;find.querySelector('input').oninput=paintLogs;loadLogs();
  return [el('div',{className:'fields'},el('label',{className:'f'},tr('l.show'),lvl),find),el('div',{className:'row'},el('a',{className:'btn',href:'/api/logs/download',download:'marketsmcp-log.jsonl',textContent:tr('l.download')}),clr),err,count,list];
}
async function loadLogs(){
  try{logData=await api('logs');if($('log-list')){$('log-err').textContent=logData.file_error?tr('l.fileerror',logData.file_error):'';paintLogs()}}
  catch(e){if($('log-err'))$('log-err').textContent=why(e)}
}
const LEVEL=['debug','info','warn','error'];
const eventText=e=>e.event==='tool'?`${who(e.source)} ${describe(e.target,e.detail)}`:tr('ev.'+e.event,e.source||'',e.target?nameOf(e.target):'',e.detail||'');
function paintLogs(){
  const min=Number($('log-level').value),q=$('log-find').value.trim().toLowerCase(),list=$('log-list'),top=list.scrollTop;
  const rows=logData.entries.map(e=>({e,text:eventText(e)+(e.ms?` (${e.ms} ms)`:''),error:e.error?message(e.error):''})).filter(x=>LEVEL.indexOf(x.e.level)>=min&&(!q||(x.text+' '+x.error).toLowerCase().includes(q)));
  $('log-count').textContent=tr('l.shown',Math.min(rows.length,300),logData.entries.length);
  list.replaceChildren(...rows.slice(0,300).map(({e,text,error})=>el('li',{title:e.detail||''},el('time',{textContent:new Date(e.time).toLocaleString(lang,{day:'2-digit',month:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit'})}),el('span',{className:'tag lv-'+e.level,textContent:tr('lvl.'+e.level)}),el('p',{},text,error?el('span',{className:'lv-error',textContent:error}):''))));
  if(!rows.length)list.append(el('li',{textContent:tr('l.empty')}));list.scrollTop=top;
}
const TOOLS={'@search':()=>searchTool(),'@connect':connectTool,'@settings':settingsTool,'@logs':logsTool};
function tool(){$('tool').replaceChildren(...(TOOLS[view]||(()=>searchTool(market())))())}

/* ===== zdarzenia ===== */
$('nav').onclick=e=>{const b=e.target.closest('button');if(b)go(b.dataset.m)};
$('next').onclick=()=>{go($('next').dataset.m);$('name').scrollIntoView({block:'start',behavior:calm?'auto':'smooth'})};
$('tog').onclick=()=>{if(busy)return;const m=market(),v=!m.enabled;run($('tog'),$('banner'),async()=>{await api('marketplace',{id:m.id,enabled:v});if(v)burst=1;await refresh();$('log1').textContent=m.name+': '+(v?tr('on'):tr('off'))})};
$('pow').onclick=async()=>{ /* wyłączenie pamięta wybór, ponowne załączenie go przywraca */
  if(busy)return;const my=++seq,off=on().length>0;let want;
  if(off){want=on().map(m=>m.id);try{localStorage.setItem(KEEP,JSON.stringify(want))}catch{}}
  else{try{want=JSON.parse(localStorage.getItem(KEEP))}catch{}want=S.marketplaces.map(m=>m.id).filter(id=>Array.isArray(want)&&want.includes(id));if(!want.length)want=S.marketplaces.map(m=>m.id)}
  busy=true;let error='';head();
  try{for(const id of want){await api('marketplace',{id,enabled:!off});if(my!==seq)return;const m=S.marketplaces.find(x=>x.id===id);m.enabled=!off;if(!off)burst=1;head();$('log1').textContent=m.name+': '+(off?tr('off'):tr('on'));await new Promise(r=>setTimeout(r,calm?0:off?60:200));if(my!==seq)return}}
  catch(e){error=why(e)}
  busy=false;await refresh();if(!S)return;
  if(error)$('banner').textContent=error;else{if(!off)burst=3;$('log1').textContent=off?tr('pow.offdone'):tr('pow.ondone',want.length)}};
$('login-form').onsubmit=e=>{e.preventDefault();const f=e.target;run(f.querySelector('button'),f.querySelector('.err'),async()=>{await api('login',{password:f.password.value});f.reset();await refresh()})};
$('logout').onclick=e=>run(e.target,$('banner'),async()=>{await api('logout',{});locked()});

/* ===== tunel ===== */
const cv=$('tun'),cx=cv.getContext('2d');let W=0,H=0,ph=0,last=0,flood=0,dots=[],vis=true;
function paint(t){
  const dt=Math.min(.05,(t-last)/1000||0);last=t;const n=S?on().length:0,max=Math.hypot(W,H);
  flood=n?Math.min(max*1.4,flood+(calm?max*2:dt*(140+flood*2.6))):Math.max(0,flood-(calm?max*2:dt*max*1.8));
  if(!calm)ph=(ph+dt*(.3+n*.09))%2;
  const a=$('pow').getBoundingClientRect(),c=cv.getBoundingClientRect(),x0=a.left-c.left+a.width/2,y0=a.top-c.top+a.height/2;
  for(let i=18;i>=0;i--){const e=i+ph,r=16*Math.pow(1.34,e),odd=i%2;cx.fillStyle=r<flood?(odd?'#1733c4':'#2444dc'):(odd?'#ff6446':'#ff7a58');cx.beginPath();cx.arc(x0,y0,r,0,7);cx.fill()}
  if(!calm)for(let k=0;k<burst*22;k++){const g=Math.random()*7,v=160+Math.random()*400;dots.push([x0,y0,Math.cos(g)*v,Math.sin(g)*v,1,3+Math.random()*6])}burst=0;
  cx.fillStyle='#ffd21f';dots=dots.filter(d=>{d[0]+=d[2]*dt;d[1]+=d[3]*dt;d[4]-=dt*.7;if(d[4]<=0)return false;cx.beginPath();cx.arc(d[0],d[1],d[5]*d[4],0,7);cx.fill();return true});
}
new ResizeObserver(()=>{const p=Math.min(2,devicePixelRatio||1);W=cv.clientWidth;H=cv.clientHeight;cv.width=W*p;cv.height=H*p;cx.setTransform(p,0,0,p,0,0);paint(performance.now())}).observe(cv);
new IntersectionObserver(e=>vis=e[0].isIntersecting).observe(cv);
requestAnimationFrame(function loop(t){if(vis&&W)paint(t);requestAnimationFrame(loop)});


await loadLang(firstLang());langSelect($('login-lang'));
$('log1').textContent=tr('hero.start');
refresh();setInterval(()=>{if(S&&!document.hidden)refresh()},5000);
