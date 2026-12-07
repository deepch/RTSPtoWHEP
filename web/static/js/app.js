// RTSPtoWHEP player. Plays a stream from config.json (window.STREAM) over
// WHEP: POST the SDP offer to /whep/{name}, set the answer, DELETE the
// session Location to stop. Reconnects when the connection drops.
(() => {
  const $ = (id) => document.getElementById(id);
  const video = $('video');
  const stage = $('stage');
  const logBox = $('log');
  const name = window.STREAM;
  const endpoint = '/whep/' + encodeURIComponent(name);
  let pc = null;
  let session = null; // Location of the current WHEP session
  let retry = null;
  let stats = null;

  // ?token=... is remembered for this browser, so the grid's iframes and
  // later visits use it too.
  const params = new URLSearchParams(location.search);
  let token = params.get('token') || '';
  try {
    if (token) localStorage.setItem('whep-token', token);
    else token = localStorage.getItem('whep-token') || '';
  } catch { /* storage blocked */ }
  const headers = () => (token ? { Authorization: 'Bearer ' + token } : {});

  $('whep-url').textContent = location.origin + endpoint;

  const log = (msg) => {
    logBox.textContent += new Date().toLocaleTimeString() + '  ' + msg + '\n';
    logBox.scrollTop = logBox.scrollHeight;
  };

  const pill = (id, text) => {
    $(id).textContent = text;
    $(id).classList.toggle('hidden', !text);
  };

  // state: connecting | live | error
  const STATES = {
    connecting: { dot: 'bg-amber-400', text: 'CONNECTING', ice: 'bg-amber-50 text-amber-700', nav: 'bg-amber-400' },
    live: { dot: 'bg-red-500 animate-pulse', text: 'LIVE', ice: 'bg-green-50 text-green-700', nav: 'bg-green-500' },
    error: { dot: 'bg-slate-400', text: 'OFFLINE', ice: 'bg-red-50 text-red-700', nav: 'bg-red-500' },
  };
  const setState = (state) => {
    const s = STATES[state];
    stage.dataset.state = state;
    $('badge-dot').className = 'size-1.5 rounded-full ' + s.dot;
    $('badge-text').textContent = s.text;
    $('ice').className = 'rounded-md px-2 py-1 font-medium ' + s.ice;
    if (state === 'error') {
      $('ice').textContent = 'offline';
      pill('rate', '');
    }
    const nav = $('nav-dot');
    if (nav) nav.className = 'size-2 shrink-0 rounded-full ' + s.nav;
  };

  // hangUp ends the WHEP session: DELETE first, so the server still knows
  // it, then close the peer.
  const hangUp = () => {
    if (session) {
      fetch(session, { method: 'DELETE', headers: headers(), keepalive: true }).catch(() => {});
      session = null;
    }
    if (pc) pc.close();
  };

  const reconnect = (why, status) => {
    log(why + ', reconnecting in 3s');
    $('error-text').textContent = why;
    $('error-title').textContent =
      status === 401 ? 'Wrong or missing token: open the page with ?token=…' :
      /maximum number of viewers/.test(why) ? 'Too many viewers' : "Can't reach the camera";
    setState('error');
    if (retry) return;
    retry = setTimeout(() => { retry = null; start(); }, status === 401 ? 30000 : 3000);
  };

  // WHEP: one recvonly transceiver per kind, a non-trickle offer, the
  // answer in the 201 response.
  async function signal(conn) {
    conn.addTransceiver('video', { direction: 'recvonly' });
    conn.addTransceiver('audio', { direction: 'recvonly' });
    await conn.setLocalDescription(await conn.createOffer());
    await new Promise((ok) => {
      if (conn.iceGatheringState === 'complete') return ok();
      conn.addEventListener('icegatheringstatechange', () => conn.iceGatheringState === 'complete' && ok());
      setTimeout(ok, 2000);
    });
    const res = await fetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/sdp', ...headers() },
      body: conn.localDescription.sdp,
    });
    const body = await res.text();
    if (res.status !== 201) {
      const err = new Error(body.trim() || res.statusText);
      err.status = res.status;
      throw err;
    }
    session = new URL(res.headers.get('Location'), location.href).href;
    log('session ' + session);
    return body;
  }

  // sentTracks lists the kinds the server sends, from the answer: browsers
  // fire ontrack for every transceiver, even one that gets no media.
  function sentTracks(sdp) {
    const out = [];
    for (const m of sdp.split(/\r?\n(?=m=)/).slice(1)) {
      const kind = m.slice(2, m.indexOf(' '));
      if (/\na=(sendonly|sendrecv)/.test(m)) out.push(kind);
    }
    return out;
  }

  // Incoming bitrate from WebRTC stats, once a second.
  function watchStats(conn) {
    clearInterval(stats);
    let last = null;
    stats = setInterval(async () => {
      if (conn !== pc) return clearInterval(stats);
      let bytes = 0;
      (await conn.getStats()).forEach((r) => { if (r.type === 'inbound-rtp') bytes += r.bytesReceived || 0; });
      const now = performance.now();
      const dt = now - (last ? last.t : now);
      if (last && dt > 0 && bytes >= last.bytes) {
        const mbps = ((bytes - last.bytes) * 8) / (dt * 1000);
        pill('rate', mbps >= 1 ? mbps.toFixed(1) + ' Mb/s' : Math.round(mbps * 1000) + ' kb/s');
      }
      last = { bytes, t: now };
    }, 1000);
  }

  async function start() {
    clearTimeout(retry);
    retry = null;
    hangUp();
    setState('connecting');
    const conn = new RTCPeerConnection({ iceServers: window.ICE_SERVERS || [] });
    pc = conn;
    const media = new MediaStream();
    video.srcObject = media;
    conn.ontrack = (e) => media.addTrack(e.track);
    conn.oniceconnectionstatechange = () => {
      if (conn !== pc) return;
      const st = conn.iceConnectionState;
      $('ice').textContent = st;
      log('ice ' + st);
      if (st === 'failed' || st === 'disconnected') reconnect('Connection ' + st);
    };
    try {
      const sdp = await signal(conn);
      await conn.setRemoteDescription({ type: 'answer', sdp });
      const tracks = sentTracks(sdp);
      log('tracks: ' + (tracks.join(', ') || 'none'));
      pill('tracks', tracks.join(' + '));
      watchStats(conn);
    } catch (err) {
      reconnect(String(err.message || err).trim(), err.status);
    }
  }

  // Some browsers fire only one of these for a muted autoplaying stream.
  for (const ev of ['playing', 'loadeddata']) video.addEventListener(ev, () => setState('live'));
  video.addEventListener('resize', () => {
    if (video.videoWidth) pill('res', video.videoWidth + '×' + video.videoHeight);
  });

  $('btn-retry').addEventListener('click', start);
  $('btn-full').addEventListener('click', () => {
    if (document.fullscreenElement) document.exitFullscreen();
    else if (stage.requestFullscreen) stage.requestFullscreen();
    else if (video.webkitEnterFullscreen) video.webkitEnterFullscreen(); // iOS Safari
  });
  $('btn-pip').addEventListener('click', () => {
    if (document.pictureInPictureElement) document.exitPictureInPicture();
    else if (video.requestPictureInPicture) video.requestPictureInPicture().catch((e) => log('pip: ' + e.message));
  });
  $('btn-snap').addEventListener('click', () => {
    if (!video.videoWidth) return;
    const c = document.createElement('canvas');
    c.width = video.videoWidth;
    c.height = video.videoHeight;
    c.getContext('2d').drawImage(video, 0, 0);
    const a = document.createElement('a');
    a.download = name + '-' + new Date().toISOString().replace(/[:.]/g, '-') + '.png';
    a.href = c.toDataURL('image/png');
    a.click();
  });
  video.addEventListener('dblclick', () => $('btn-full').click());

  // Browsers pause background tabs; resume when the tab is visible again.
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && pc && ['failed', 'disconnected', 'closed'].includes(pc.iceConnectionState)) start();
  });
  // Leave the server a clean hang-up.
  addEventListener('pagehide', hangUp);
  start();
})();
