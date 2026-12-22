<script>
  import { onMount, tick } from 'svelte'
  import {
    LayoutGrid,
    Plus,
    Search,
    RefreshCw,
    Star,
    Laptop,
    Smartphone,
    Server,
    Copy,
    Terminal,
    Globe,
    Braces,
    Check,
    X,
    Link2,
    CircleHelp,
    Pause,
    Play,
    Trash2,
    ArrowUpRight,
    Monitor,
    Network,
    Route,
    ChevronRight,
    SlidersHorizontal,
    Power,
    Settings,
  } from '@lucide/svelte'
  import Mesh from './Mesh.svelte'
  import logo from '../../icon.png'
  let { call } = $props()
  let nets = $state([])
  let page = $state('all')
  let filter = $state('')
  let online = $state(false)
  let loading = $state(true)
  let refreshing = $state(false)
  let busy = $state(false)
  let always = $state(false)
  let draft = $state(false)
  let startup = $state(null)
  let startupDraft = $state(false)
  let startupError = $state('')
  let settingsRequest = 0
  let dialog = $state()
  let mode = $state('')
  let label = $state('')
  let port = $state(1055)
  let user = $state('')
  let selected = $state()
  let protocol = $state('http')
  let dns = $state(false)
  let toast = $state('')
  let timer = $state()
  let failure = $state('')
  let message = $state('')
  let stars = $state(JSON.parse(localStorage.getItem('stars') || '[]'))
  let system = $state('windows')
  let version = $state('dev')
  let platform = $derived(system === 'linux' ? 'Linux' : 'Windows')
  const running = (n) => n.State === 'Running'
  const describe = (n) =>
    n.Problem
      ? '연결 오류'
      : n.Paused
        ? '일시 정지'
        : n.CanLogin
          ? '로그인 필요'
          : {
              Running: '연결됨',
              Stopped: '연결 끊김',
              NeedsLogin: '로그인 필요',
              NeedsMachineAuth: '관리자 승인 대기',
            }[n.State] || '연결 중'
  const kind = (d) =>
    /android|ios/i.test(d.OS)
      ? Smartphone
      : /linux|bsd/i.test(d.OS)
        ? Server
        : /mac/i.test(d.OS)
          ? Laptop
          : Monitor
  const color = (n) => ['#497fff', '#a579f6', '#1db4a1', '#f09953'][nets.indexOf(n) % 4]
  let current = $derived(nets.find((n) => n.ID === page))
  const routeFor = (n, name) => n?.Links?.find((l) => l.Name === name?.toLowerCase())
  const autoLink = (d) => d.n.Links?.find((link) => link.Host === d.IP)
  let eligible = $derived(devices.filter((d) => d.n.ID !== system && running(d.n) && !d.Local))
  let autoLinks = $derived(eligible.map(autoLink).filter(Boolean))
  let activeCount = $derived(autoLinks.filter((l) => l.Status === 'active').length)
  let problems = $derived(autoLinks.filter((l) => l.Status === 'failed'))
  let manualCount = $derived(nets.reduce((sum, n) => sum + (n.Routes?.length ?? 0), 0))
  let available = $derived(eligible.length)
  let selectedRoute = $derived(
    routeFor(
      nets.find((n) => n.ID === selected?.n.ID),
      selected?.Name,
    ),
  )
  let links = $derived(
    nets
      .filter((n) => page === 'all' || page === n.ID)
      .flatMap((n) => (n.Links || []).map((link) => ({ ...link, n }))),
  )
  const routeText = (link) =>
    ({
      active: '모든 TCP 포트 · ' + link.IP,
      starting: '관리자 승인 및 연결 대기 중',
      failed: link.Problem,
      stopped: '라우팅 중지됨',
      paused: '일시 정지됨',
    })[link.Status] || ''
  let devices = $derived(
    nets.flatMap((n) => (n.Devices || []).map((d) => ({ ...d, Icon: kind(d), n, key: n.ID + '/' + d.IP }))),
  )
  let listed = $derived(
    devices.filter((d) => page === 'all' || page === d.n.ID || (page === 'stars' && stars.includes(d.key))),
  )
  let shown = $derived(
    listed.filter(
      (d) =>
        (!online || d.Online) &&
        [d.Name, d.IP, d.DNS, d.OS, d.n.Label, always ? autoLink(d)?.Name : '']
          .join(' ')
          .toLowerCase()
          .includes(filter.toLowerCase().trim()),
    ),
  )
  let heading = $derived(current?.Label || (page === 'stars' ? '즐겨찾기' : '모든 기기'))
  let banner = $derived(page === 'all' && !nets.some((n) => n.ID !== system))
  let address = $derived(
    selected ? (dns ? selected.DNS : selected.IP.includes(':') ? '[' + selected.IP + ']' : selected.IP) : '',
  )
  let command = $derived(
    selected
      ? (system === 'linux' ? 'curl ' : 'curl.exe ') +
          (selected.n.Port
            ? '--noproxy no-bypass.invalid --proxy socks5h://127.0.0.1:' + selected.n.Port + ' '
            : '') +
          protocol +
          '://' +
          address +
          ':' +
          port +
          '/'
      : '',
  )
  function note(text) {
    toast = text
    clearTimeout(timer)
    timer = setTimeout(() => (toast = ''), 2800)
  }
  async function copy(value) {
    try {
      await navigator.clipboard.writeText(value)
      note('클립보드에 복사했어요.')
    } catch {
      note('클립보드에 접근할 수 없습니다.')
    }
  }
  function go(id) {
    page = id
    filter = ''
    online = false
  }
  function toggle(key) {
    stars = stars.includes(key) ? stars.filter((k) => k !== key) : [...stars, key]
    localStorage.setItem('stars', JSON.stringify(stars))
  }
  async function refresh(manual = false) {
    if (refreshing) return
    refreshing = true
    try {
      const [data, prefs] = await Promise.all([call('Networks'), call('GetSettings')])
      nets = data
      always = prefs.AlwaysRoute
      system = prefs.Platform
      version = prefs.Version
      failure = ''
      if (manual) note('목록을 새로 고쳤어요.')
    } catch (e) {
      failure = String(e)
    } finally {
      loading = false
      refreshing = false
    }
  }
  onMount(() => {
    refresh()
    const poll = setInterval(() => {
      if (!busy && !document.hidden) refresh()
    }, 3500)
    return () => {
      clearInterval(poll)
      clearTimeout(timer)
    }
  })
  async function open(type, d = null) {
    mode = type
    if (type === 'settings') {
      draft = always
      startup = null
      startupDraft = false
      startupError = ''
      const request = ++settingsRequest
      call('StartAtLogin')
        .then((on) => {
          if (request === settingsRequest) startupDraft = startup = on
        })
        .catch((e) => {
          if (request === settingsRequest) startupError = String(e)
        })
    }
    selected = d
    message = ''
    protocol = 'http'
    dns = false
    if (type === 'add') {
      label = ''
      port = 1055
      while (nets.some((n) => n.Port === port)) port++
    }
    if (d) {
      port = type === 'ssh' ? 22 : 80
      user = localStorage.getItem('ssh/' + d.key) || ''
    }
    await tick()
    dialog.showModal()
    dialog.querySelector('input')?.focus()
  }
  async function act(fn) {
    if (busy) return
    busy = true
    message = ''
    try {
      await fn()
      dialog.close()
      await refresh()
    } catch (e) {
      if (dialog.open) message = String(e)
      else note(String(e))
    } finally {
      busy = false
    }
  }
  function change(op) {
    const id = current.ID
    return act(async () => {
      await call('Change', id, op)
      if (op === 'remove') go('all')
    })
  }
  function submit(e) {
    e.preventDefault()
    if (mode === 'remove') return change('remove')
    act(async () => {
      if (mode === 'settings') {
        const changeStartup = startup !== null && startupDraft !== startup
        if (draft !== always || changeStartup) {
          try {
            await call('SaveSettings', {
              AlwaysRoute: draft,
              ...(changeStartup ? { StartAtLogin: startupDraft } : {}),
            })
          } catch (e) {
            await refresh()
            if (changeStartup) {
              try {
                startup = await call('StartAtLogin')
              } catch (readError) {
                startup = null
                startupError = String(readError)
              }
            }
            throw e
          }
          always = draft
          note('설정을 저장했어요.')
        }
        return
      }
      if (mode === 'route') {
        await call('SetRoute', selected.n.ID, selected.Name, !selectedRoute)
        return
      }
      if (mode === 'add') {
        go(await call('Add', label, port))
        return
      }
      if (mode === 'ssh') {
        await call('SSH', selected.n.ID, selected.IP, user, port)
        localStorage.setItem('ssh/' + selected.key, user)
        return
      }
      if (mode === 'web') {
        await call('Web', selected.n.ID, selected.IP, port, protocol === 'https', dns)
        return
      }
      if (mode === 'api') await copy(command)
    })
  }
</script>

<aside>
  <div class="logo"><img alt="" src={logo} />Manticore</div>
  <nav>
    <button class={[{ active: page === 'all' }]} onclick={() => go('all')}>
      <LayoutGrid />모든 기기 <small>{devices.length}</small>
    </button>
    <button class={[{ active: page === 'stars' }]} onclick={() => go('stars')}><Star />즐겨찾기</button>
    <div class="side-title">
      TAILNETS<button title="Tailnet 추가" onclick={() => open('add')}><Plus /></button>
    </div>
    {#each nets as n (n.ID)}
      <button class={['navnet', { active: page === n.ID }]} onclick={() => go(n.ID)} title={n.Label}>
        <span class="badge" style:--tint={color(n)}>{n.Label[0]?.toUpperCase()}</span>
        <span class="shrink">{n.Label}<em>{n.ID === system ? platform + ' · ' : ''}{describe(n)}</em></span>
        <i class={[{ live: running(n) }]}></i>
      </button>
    {/each}
  </nav>
  <footer>
    <button disabled={loading || busy} onclick={() => open('settings')}>
      <Settings />설정
      {#if always}<small class={{ activeAuto: problems.length === 0 }}>
          {problems.length ? '라우팅 확인' : '자동 라우팅'}
        </small>{/if}
    </button>
    <div><button onclick={() => open('help')}><CircleHelp />사용 안내</button><span>{version}</span></div>
  </footer>
</aside>
<main>
  <header>
    <div class="title">
      <h1 title={heading}>{heading}</h1>
      <b>{listed.length}</b>
    </div>
    <div class="actions">
      <button class="square" title="새로 고침" disabled={refreshing} onclick={() => refresh(true)}>
        <RefreshCw class={refreshing ? 'spin' : ''} />
      </button>
      {#if !banner}<button class="primary" onclick={() => open('add')}><Plus />Tailnet 추가</button>{/if}
    </div>
  </header>
  {#if failure}<section class="warning">{failure}</section>{/if}
  {#if banner}
    <section class="banner">
      <Mesh />
      <div>
        <h2>다른 Tailnet 연결하기</h2>
        <p>기존 연결을 유지하면서 다른 네트워크의 기기도 사용하세요.</p>
        <button class="primary" onclick={() => open('add')}><Plus />Tailnet 추가</button>
      </div>
    </section>
  {:else if current}
    <section class="detail">
      <div class="summary">
        <span class="badge" style:--tint={color(current)}><Network /></span>
        <div class="grow">
          <strong><i class={[{ live: running(current) }]}></i>{describe(current)}</strong>
          <p>{current.Domain || current.Label}{current.SelfIP ? ' · ' + current.SelfIP : ''}</p>
        </div>
        {#if current.ID !== system}
          {#if current.CanLogin}<button
              class="primary"
              disabled={busy}
              onclick={() => act(() => call('Login', current.ID))}
            >
              로그인<ArrowUpRight />
            </button>{/if}
          {#if current.Paused || current.Problem}<button disabled={busy} onclick={() => change('connect')}>
              <Play />다시 연결
            </button>
          {:else}<button disabled={busy} onclick={() => change('pause')}><Pause />일시 정지</button>{/if}
          <button class="square" title="Tailnet 삭제" disabled={busy} onclick={() => open('remove')}>
            <Trash2 />
          </button>
        {/if}
      </div>
      {#if current.Problem}<p class="warn">{current.Problem}</p>{/if}
      {#if current.ID === system}<p>{platform}의 Tailscale 앱에서 이 연결을 관리합니다.</p>
      {:else if running(current)}<button
          class="link"
          onclick={() => copy('socks5h://127.0.0.1:' + current.Port)}
        >
          <Link2 />SOCKS5 · 127.0.0.1:{current.Port}<Copy />
        </button>
      {:else if current.CanLogin}<p>로그인을 눌러 브라우저에서 추가할 Tailnet을 선택하세요.</p>{/if}
    </section>
  {:else if page === 'all'}
    <div class="strip">
      {#each nets as n (n.ID)}
        <button onclick={() => go(n.ID)}>
          <i class={[{ live: running(n) }]}></i><span class="shrink">{n.Label}</span>{describe(n)}
          <ChevronRight />
        </button>
      {/each}
    </div>
  {/if}
  {#if always && page !== system}
    <div class="device-link auto-summary">
      <Route />
      <div class="grow">
        <strong>전체 기기 자동 라우팅</strong>
        <em>
          {available
            ? '자동 라우팅 대상 ' + available + '대 중 ' + activeCount + '대 적용'
            : '자동 라우팅 대상 기기가 없습니다.'}
        </em>
        {#if problems.length}<em class="warn">{problems.length}대 확인 필요 · {problems[0].Problem}</em>{/if}
      </div>
      {#if problems.length}<button disabled={busy} onclick={() => act(() => call('RetryRoutes'))}>
          다시 시도
        </button>{/if}
      <button disabled={busy} onclick={() => open('settings')}>설정</button>
    </div>
  {:else}
    {#each links as link (link.n.ID + '/' + link.Name)}
      <div class="device-link">
        <Route />
        <div class="grow">
          <strong>{link.Name}</strong> · {link.n.Label}
          <em class={{ warn: link.Status === 'failed' }}>{routeText(link)}</em>
        </div>
        {#if ['failed', 'stopped'].includes(link.Status) && running(link.n)}
          <button disabled={busy} onclick={() => act(() => call('SetRoute', link.n.ID, link.Name, true))}>
            다시 시도
          </button>
        {/if}
        <button disabled={busy} onclick={() => open('route', { Name: link.Name, n: link.n })}>해제</button>
      </div>
    {/each}
  {/if}
  <div class="tools">
    <label class="search">
      <Search /><input placeholder="기기 이름 또는 IP 검색" bind:value={filter} />{#if filter}<button
          title="검색 지우기"
          onclick={() => (filter = '')}
        >
          <X />
        </button>{/if}
    </label>
    <button class={[{ chosen: online }]} aria-pressed={online} onclick={() => (online = !online)}>
      {#if online}<Check />{:else}<SlidersHorizontal />{/if}온라인만
    </button>
  </div>
  <div class="table">
    <div class="row head">
      <span>기기 이름</span><span>Tailnet</span><span>IP 주소</span><span>상태</span><span>연결</span>
    </div>
    {#each shown as d (d.key)}
      <div class="row">
        <div class="name">
          <button
            title="즐겨찾기"
            class={['star', { marked: stars.includes(d.key) }]}
            onclick={() => toggle(d.key)}
          >
            <Star />
          </button>
          <div class="machine"><d.Icon /></div>
          <div class="shrink" title={d.DNS || d.Name}>
            {d.Name}<em>
              {d.OS || '기타'}{#if d.Local}
                · 이 PC{:else if always && autoLink(d) && autoLink(d).Name !== d.Name.toLowerCase()}
                · {autoLink(d).Name}{/if}
            </em>
          </div>
        </div>
        <button class="plain net" title={d.n.Label} onclick={() => go(d.n.ID)}>
          <span style:background={color(d.n)}></span><span class="shrink">{d.n.Label}</span>
        </button>
        <button class="plain ip" title={d.IP + ' 복사'} onclick={() => copy(d.IP)}>
          <span class="shrink">{d.IP}</span><Copy />
        </button>
        <div class={['state', { connected: d.Online }]}>
          <i class={[{ live: d.Online }]}></i>{d.Online ? '온라인' : '오프라인'}
        </div>
        <div class="shortcuts">
          {#if d.n.ID !== system && always && !d.Local}
            <button
              class={{ routed: autoLink(d)?.Status === 'active', warn: autoLink(d)?.Status === 'failed' }}
              title={autoLink(d) ? autoLink(d).Name + ' · ' + routeText(autoLink(d)) : '자동 라우팅 대기 중'}
              onclick={() => (autoLink(d)?.Status === 'active' ? copy(autoLink(d).Name) : open('settings'))}
            >
              <Route />
            </button>
          {:else if d.n.ID !== system && !always && d.DNS}
            <button
              class={{ routed: !!routeFor(d.n, d.Name) }}
              title={routeFor(d.n, d.Name) ? '상시 라우팅 해제' : '상시 라우팅'}
              onclick={() => open('route', d)}
            >
              <Route />
            </button>
          {/if}
          <button title="SSH 연결" onclick={() => open('ssh', d)}><Terminal /></button>
          <button title="웹에서 열기" onclick={() => open('web', d)}><Globe /></button>
          <button title="API 명령 복사" onclick={() => open('api', d)}><Braces /></button>
        </div>
      </div>
    {:else}
      <div class="empty">
        <div class="machine">
          {#if page === 'stars'}<Star />{:else}<Monitor />{/if}
        </div>
        {#if loading}기기를 불러오는 중…
        {:else if filter || online}검색 조건과 일치하는 기기가 없습니다.<button
            class="link"
            onclick={() => go(page)}
          >
            필터 초기화
          </button>
        {:else if page === 'stars'}즐겨찾는 기기가 없습니다.
          <p>기기 이름 옆의 별을 눌러 추가하세요.</p>
        {:else if current && !running(current)}{describe(current)}
          <p>연결되면 이곳에 기기가 표시됩니다.</p>
        {:else if !nets.some(running)}연결된 Tailnet이 없습니다.
          <p>{platform}에서 Tailscale을 연결하거나 Tailnet을 추가하세요.</p>
        {:else}다른 기기가 없습니다.
          <p>이 컴퓨터를 제외한 기기가 여기에 표시됩니다.</p>{/if}
      </div>
    {/each}
  </div>
</main>
<dialog
  bind:this={dialog}
  oncancel={(e) => {
    if (busy) e.preventDefault()
  }}
>
  <form onsubmit={submit}>
    <div class="title">
      <h2>
        {{
          add: 'Tailnet 추가',
          ssh: 'SSH 연결',
          web: '웹에서 열기',
          api: 'API 명령 복사',
          route: selectedRoute ? '상시 라우팅 해제' : '상시 라우팅',
          help: '사용 안내',
          settings: '설정',
          remove: 'Tailnet 삭제',
        }[mode]}
      </h2>
      <button type="button" disabled={busy} class="plain close" title="닫기" onclick={() => dialog.close()}>
        <X />
      </button>
    </div>
    {#if mode === 'settings'}
      <div class="routing-settings">
        <div class="switch-row">
          <Power />
          <strong id="startup-label">로그인 시 자동 실행</strong>
          <button
            type="button"
            role="switch"
            aria-checked={startupDraft}
            aria-labelledby="startup-label"
            aria-describedby="startup-description"
            class="switch"
            disabled={busy || startup === null}
            onclick={() => (startupDraft = !startupDraft)}
          >
            <span></span>
          </button>
        </div>
        <p id="startup-description">
          {platform} 로그인 후 창을 열지 않고 트레이에서 시작합니다. 일시 정지한 연결은 그대로 둡니다.
        </p>
        {#if startupError}
          <p role="alert" class="warn">자동 실행 상태를 확인하지 못했어요. {startupError}</p>
        {:else if startup === null}
          <p>시작 프로그램 등록 상태 확인 중…</p>
        {:else if startupDraft && (draft || manualCount > 0)}
          <p>로그인 후 라우팅을 시작할 때 관리자 승인이 필요할 수 있습니다.</p>
        {/if}
      </div>
      <div class="routing-settings">
        <div class="switch-row">
          <Route />
          <strong id="routing-label">상시 라우팅 항상 켜기</strong>
          <button
            type="button"
            role="switch"
            aria-checked={draft}
            aria-labelledby="routing-label"
            class="switch"
            disabled={busy}
            onclick={() => (draft = !draft)}
          >
            <span></span>
          </button>
        </div>
        <p>이 PC를 제외한 추가 Tailnet의 기기에 적용합니다. 트레이에서도 5초마다 기기 목록을 확인합니다.</p>
      </div>
      <div class="scope">
        <div>
          <span>적용 범위</span><strong>
            {draft ? '모든 기기 · ' + available + '대' : '직접 선택한 기기 · ' + manualCount + '대'}
          </strong>
        </div>
        <div><span>{platform} 기본 연결</span><strong>변경 없음</strong></div>
      </div>
      {#if draft}
        <p>
          관리자 승인 후 도우미가 가상 어댑터와 hosts 항목을 관리합니다. 새 기기마다 다시 묻지 않습니다. 앱
          재실행 시 다시 승인해야 할 수 있습니다.
        </p>
        <p>기기 이름은 이 PC 전체에 적용됩니다. 신뢰하는 Tailnet에서 사용하세요.</p>
      {:else}
        <p>
          자동으로 추가한 경로는 해제하고, 이전에 기기별로 켜 둔 경로는 유지합니다. SSH와 웹, API 연결은 계속
          사용할 수 있습니다.
        </p>
      {/if}
    {:else if mode === 'help'}
      <h3>{platform} 연결</h3>
      <p>기존 Tailscale 계정의 기기는 {platform}에서 직접 연결합니다.</p>
      <h3>추가 Tailnet</h3>
      <p>
        이름과 포트를 지정한 다음 로그인하세요. SSH는 OpenSSH로, 웹은 별도 Chrome 계열 브라우저 프로필로
        열립니다. API 버튼으로 curl 명령을 복사할 수 있습니다.
      </p>
      <h3>상시 라우팅</h3>
      <p>
        설정에서 전체 자동 라우팅을 켜거나 기기별로 경로 아이콘을 누르세요. 자동 모드에서는 파란 경로 아이콘을
        눌러 실제 접속 이름을 복사할 수 있습니다.
      </p>
      <h3>로컬 프록시와 종료</h3>
      <p>
        이 PC의 다른 프로그램도 인증 없이 로컬 포트로 해당 기기에 접근할 수 있습니다. 창을 닫으면 트레이에서
        계속 실행됩니다. 완전히 종료하려면 트레이 메뉴에서 종료를 선택하세요.
      </p>
    {:else if mode === 'route' && selected}
      <p>{selected.n.Label} · <strong>{selected.Name}</strong></p>
      {#if selectedRoute}
        <p>
          이 기기의 가상 경로와 Manticore가 추가한 hosts 항목을 지우고, 다음 실행부터 자동으로 연결하지
          않습니다.
        </p>
      {:else}
        <p>포트를 따로 등록할 필요 없이 이 PC의 모든 앱에서 기기 이름과 원래 TCP 포트를 사용합니다.</p>
        <code>http://{selected.Name}:1234<br />http://{selected.Name}:13131</code>
        <p>
          {platform}에 임시 {system === 'linux' ? 'TUN' : 'Wintun'} 어댑터와 hosts 항목을 만듭니다. 설정은 저장되며
          앱 재실행 및 연결 재개 시 관리자 승인 창이 다시 뜰 수 있습니다.
        </p>
      {/if}
    {:else if mode === 'remove'}
      <p>
        {current?.Label} 연결과 이 PC에 저장된 노드 인증 정보를 삭제합니다. 브라우저 프로필과 Tailscale 관리 콘솔의
        기기 기록은 유지됩니다.
      </p>
    {:else}
      {#if mode === 'add'}
        <p>여기서 사용할 이름을 정한 뒤 브라우저에서 로그인하세요.</p>
        <label>
          표시 이름<input required maxlength="40" placeholder="예: 회사 네트워크" bind:value={label} />
        </label>
      {:else if selected}
        <p>{selected.n.Label} · {selected.Name} ({selected.IP})</p>
        {#if mode === 'ssh'}
          <label>SSH 사용자<input required placeholder="예: ubuntu" bind:value={user} /></label>
        {:else}
          <label>
            프로토콜<select
              bind:value={protocol}
              onchange={(e) => {
                port = e.currentTarget.value === 'https' ? 443 : 80
                dns = !!selected.DNS && port === 443
              }}
            >
              <option value="http">HTTP</option><option value="https">HTTPS</option>
            </select>
          </label>
          {#if selected.DNS}<label class="check">
              <input type="checkbox" bind:checked={dns} />DNS 이름 사용 · {selected.DNS}
            </label>{/if}
        {/if}
      {/if}
      <label>
        {mode === 'add' ? '로컬 SOCKS5 포트' : '포트'}<input
          required
          type="number"
          min={mode === 'add' ? 1024 : 1}
          max="65535"
          bind:value={port}
        />
      </label>
      {#if mode === 'add'}<p>이 PC의 프로그램에서 127.0.0.1로 접근할 수 있습니다.</p>{/if}
      {#if mode === 'api'}<code>{command}</code>{/if}
    {/if}
    {#if message}<p class="warn" role="alert">{message}</p>{/if}
    <div class="end">
      {#if mode !== 'help'}<button type="button" disabled={busy} onclick={() => dialog.close()}>
          취소
        </button>{/if}
      <button class={['primary', { danger: mode === 'remove' }]} disabled={busy} type="submit">
        {busy
          ? '처리 중…'
          : {
              route: selectedRoute ? '해제' : '라우팅 켜기',
              settings: '저장',
              add: '추가',
              ssh: '연결',
              web: '열기',
              api: '복사',
              help: '확인',
              remove: '삭제',
            }[mode]}
      </button>
    </div>
  </form>
</dialog>
{#if toast}<div role="status" class="toast">{toast}</div>{/if}
