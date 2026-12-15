/* Smooth scroll to the bottom (Dec 2026). WebKit fixes a smooth scrollTo's end point when it starts and has no
   scroll anchoring, so when the list below grows while it glides (lazy rows, images, a message arriving) the scroll
   stops short; a chat app's own "jump to latest" arrow left the owner several messages up in Argus but not in Chrome. This
   page script follows a smooth scroll aimed at the bottom until it really is there, unless the user scrolls. */
#define ARGUS_FOLLOW_BOTTOM_JS \
    "(()=>{if(window.__argusFollow)return;window.__argusFollow=1;\n"\
    "const near=(el,t)=>t>=el.scrollHeight-el.clientHeight-4;\n"\
    "const root=()=>document.scrollingElement||document.documentElement;\n"\
    "let stop=0;[\"wheel\",\"touchstart\",\"keydown\",\"mousedown\"].forEach(e=>addEventListener(e,()=>stop++,{capture:true,passive:true}));\n"\
    "function follow(el){const s=stop,end=performance.now()+2500;let last=-1,still=0;\n"\
    "const tick=()=>{if(s!==stop||performance.now()>end||!el.isConnected&&el!==root())return;\n"\
    "const y=el.scrollTop,max=el.scrollHeight-el.clientHeight;if(y>=max-1)return;\n"\
    "if(Math.abs(y-last)<0.5){if(++still>=3){el.scrollTop=max;still=0;}}else still=0;last=y;requestAnimationFrame(tick);};requestAnimationFrame(tick);}\n"\
    "function wrap(proto,name,elOf){const f=proto[name];if(!f)return;proto[name]=function(a,b){const r=f.apply(this,arguments);try{const el=elOf(this);\n"\
    "if(a&&typeof a===\"object\"&&a.behavior===\"smooth\"&&a.top!=null){const t=name===\"scrollBy\"?el.scrollTop+a.top:a.top;if(near(el,t))follow(el);}}catch(e){}return r;};}\n"\
    "wrap(Element.prototype,\"scrollTo\",x=>x);wrap(Element.prototype,\"scroll\",x=>x);wrap(Element.prototype,\"scrollBy\",x=>x);\n"\
    "wrap(window,\"scrollTo\",root);wrap(window,\"scroll\",root);wrap(window,\"scrollBy\",root);\n"\
    "const siv=Element.prototype.scrollIntoView;if(siv)Element.prototype.scrollIntoView=function(o){const r=siv.apply(this,arguments);try{if(o&&typeof o===\"object\"&&o.behavior===\"smooth\"&&o.block!==\"start\"&&o.block!==\"center\"){let p=this.parentElement;while(p&&!(p.scrollHeight>p.clientHeight+1&&/(auto|scroll)/.test(getComputedStyle(p).overflowY)))p=p.parentElement;const el=p||root();if(near(el,el.scrollTop+this.getBoundingClientRect().bottom))follow(el);}}catch(e){}return r;};\n"\
    "})();"
