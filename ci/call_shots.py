# v0.19 Call Blaze shots, dark and light (called from ci/shots.py; same radius guard): the call screen
# listening, thinking, Blaze speaking, muted, the voice menu, a call that can't start, and reduced motion.
import pathlib


def run(b, root, out, mock, url, sample, guard):
    allerrs = []
    cm = (root / "ci" / "call-mock.js").read_text()
    for theme in ("light", "dark"):
        pg = b.new_page(viewport={"width": 1280, "height": 820}, device_scale_factor=1)
        pg.add_init_script(f"window.__theme='{theme}';window.__sample='{sample}';" + mock + cm)
        errs = []
        pg.on("pageerror", lambda e: errs.append(str(e)))
        guard(pg, errs)
        pg.goto(url); pg.wait_for_timeout(700)
        if not pg.evaluate("!!document.querySelector('#top #callBtn')"):
            errs.append("call: the Call button should be in the top bar")
        pg.evaluate("Shell.go('chat')"); pg.wait_for_timeout(400)
        if not pg.evaluate("!!document.querySelector('#composer #ccall, #ccall')"):
            errs.append("call: the composer should have a Call button next to the mic")
        pg.evaluate("document.querySelector('#callBtn').click()"); pg.wait_for_timeout(1200)
        if pg.evaluate("Call.state") != "listening":
            errs.append("call: after the greeting the call should be listening, got " + str(pg.evaluate("Call.state")))
        if "Hey Luke, go ahead." not in pg.evaluate("window.__call.said.join('|')"):
            errs.append("call: Blaze should greet when the call connects")
        # hold the frame: no more live mic level
        freeze = "() => { const c = Call.call; if (c.audio) c.audio.node.onaudioprocess = null; }"
        pg.evaluate(freeze)
        pg.evaluate("() => { const c = Call.call; c.secs = 74; document.querySelector('.ctime').textContent = '1:14'; c.partial = 'What\\u2019s the weather like this aftern'; c.level = .62; Call._set('hearing'); }")
        pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"call-listening-{theme}.png"))
        # the caller finished: whisper → the chat turn
        pg.evaluate("Call._heard(window.__call.heard)"); pg.wait_for_timeout(300)
        pg.evaluate("fire('tool', {id: 't1', name: 'web_search', args: '{\"query\":\"Lusaka weather this afternoon\"}'})"); pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"call-thinking-{theme}.png"))
        if pg.evaluate("Call.state") != "thinking":
            errs.append("call: after a turn Blaze should be thinking")
        if window_sent := pg.evaluate("window.__call.sent"):
            if window_sent[-1] != "What's the weather like this afternoon?":
                errs.append("call: the heard words should go to the chat as they are: " + str(window_sent))
        else:
            errs.append("call: the turn should be sent to the chat")
        if "What's the weather like" not in pg.evaluate("document.querySelector('#log').innerText"):
            errs.append("call: the turn should show in the one chat")
        # Blaze speaks the reply sentence by sentence
        pg.evaluate("window.__call.hold = true; fire('call_say', {id: 'c1', text: 'It\\u2019s sunny in Lusaka this afternoon, about 29 degrees.', final: false})"); pg.wait_for_timeout(200)
        pg.evaluate("fire('call_say', {id: 'c2', text: 'A light breeze, and no rain until the weekend.', final: false})"); pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"call-speaking-{theme}.png"))
        if pg.evaluate("Call.state") != "speaking":
            errs.append("call: Blaze should be talking")
        # barge-in: a click stops the voice and listens
        pg.evaluate("document.querySelector('.corb').click()"); pg.wait_for_timeout(200)
        if pg.evaluate("Call.state") != "listening" or not pg.evaluate("window.__call.cancelled"):
            errs.append("call: cutting in should stop Blaze's voice and listen")
        pg.evaluate("fire('call_say', {id: 'c3', text: 'Words after the cut.', final: true})"); pg.wait_for_timeout(200)
        if "Words after the cut." in pg.evaluate("window.__call.said.join('|')"):
            errs.append("call: after cutting in, the rest of the reply must not be spoken")
        # mute
        pg.evaluate("document.querySelector('.callscreen .mute').click()"); pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"call-muted-{theme}.png"))
        if pg.evaluate("Call.state") != "muted" or pg.evaluate("document.querySelector('.callscreen .mute').getAttribute('aria-pressed')") != "true":
            errs.append("call: mute should show muted")
        pg.evaluate("document.querySelector('.callscreen .mute').click()"); pg.wait_for_timeout(150)
        # voice menu
        pg.evaluate("document.querySelector('.callscreen .voicebtn').click()"); pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"call-voice-{theme}.png"))
        if pg.evaluate("document.querySelectorAll('#callVoicePop .opt').length") < 3:
            errs.append("call: the voice menu should list voices and the system voice")
        pg.evaluate("document.querySelector('#callVoicePop .crate button[data-r=\"1.2\"]').click()"); pg.wait_for_timeout(100)
        if pg.evaluate("localStorage.getItem('blaze-call-rate')") != "1.2":
            errs.append("call: speed should be saved")
        # "bye" hangs up after Blaze says goodbye
        pg.evaluate("window.__call.hold = false; document.querySelector('#callVoicePop') && document.querySelector('#callVoicePop').remove(); Call._heard('Bye.')"); pg.wait_for_timeout(700)
        if pg.evaluate("!!document.querySelector('#callScreen')") or pg.evaluate("window.__call.ended") < 1 or "Talk soon." not in pg.evaluate("window.__call.said.join('|')"):
            errs.append("call: bye should say goodbye and end the call")
        # End button
        pg.evaluate("Call.open()"); pg.wait_for_timeout(900)
        pg.evaluate("document.querySelector('.callscreen .hang').click()"); pg.wait_for_timeout(400)
        if pg.evaluate("!!document.querySelector('#callScreen')"):
            errs.append("call: End should close the call screen")
        # no speech-to-text: a plain line and the setup button
        pg.evaluate("""() => { const A = window.go.main.App; const s = A.CallStart; window.__cs = s;
          A.CallStart = async () => ({ ...(await s()), whisper: false }); window.__sr = window.webkitSpeechRecognition; window.webkitSpeechRecognition = undefined; window.SpeechRecognition = undefined; Call.open(); }"""); pg.wait_for_timeout(1000)
        pg.screenshot(path=str(out / f"call-blocked-{theme}.png"))
        if pg.evaluate("Call.state") != "blocked" or "Set up voice input" not in pg.evaluate("document.querySelector('.cnote').innerText"):
            errs.append("call: without speech-to-text the call should say so plainly")
        pg.evaluate("Call.end(); window.go.main.App.CallStart = window.__cs; window.webkitSpeechRecognition = window.__sr; 0"); pg.wait_for_timeout(300)
        if errs:
            print("JS errors:", errs); allerrs.extend(f"call {theme}: {e}" for e in errs)
        pg.close()
    # reduced motion: nothing breathes or spins
    pg = b.new_page(viewport={"width": 1280, "height": 820}, device_scale_factor=1, reduced_motion="reduce")
    pg.add_init_script(f"window.__theme='dark';window.__sample='{sample}';" + mock + cm)
    errs = []
    pg.on("pageerror", lambda e: errs.append(str(e)))
    guard(pg, errs)
    pg.goto(url); pg.wait_for_timeout(700)
    pg.evaluate("window.__call.hold = true; Call.open()"); pg.wait_for_timeout(1000)
    still = pg.evaluate("""() => { const el = document.querySelector('#callScreen'); const h = el.querySelector('.chalo.h1');
      return { still: el.classList.contains('still'), anim: getComputedStyle(h).animationName, state: Call.state }; }""")
    pg.screenshot(path=str(out / "call-speaking-reduced-motion-dark.png"))
    if not still["still"] or still["anim"] not in ("none", "") or still["state"] != "speaking":
        errs.append("call: reduced motion should stop the breathing halos: " + str(still))
    if errs:
        print("JS errors:", errs); allerrs.extend(f"call reduced-motion: {e}" for e in errs)
    pg.close()
    return allerrs
