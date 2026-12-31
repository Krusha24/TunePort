import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  ArrowRight,
  ArrowRightLeft,
  Archive,
  Check,
  Copy,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Clipboard,
  FolderOpen,
  Minus,
  Square,
  PanelLeftClose,
  PanelLeftOpen,
  UserRound,
  CircleAlert,
  CircleHelp,
  Download,
  Database,
  ExternalLink,
  FileJson,
  History,
  Library,
  Link2,
  LoaderCircle,
  Music2,
  Pause,
  Play,
  Plus,
  RotateCcw,
  Search,
  Settings as SettingsIcon,
  SlidersHorizontal,
  Trash2,
  Unplug,
  X,
} from 'lucide-react'
import { api, type Collection, type DataKind, type DataUsage, type LocalEntry, type Result, type Settings, type Source, type Transfer, type SearchState, type UpdateResult } from './api'
import '@fontsource-variable/inter'
import './style.css'
import { version } from '../package.json'
import { BulkReview, undoable } from './BulkReview'
import type { Candidate, ReviewMark } from './api'
import { changeLanguage, collator, language, locale, message, preference, tr, type Language } from './i18n'

const defaults: Settings = {
  SessionOnly: false,
  KeepDuplicates: false,
  ClientID: '',
  Mode: 'balanced',
  Budget: 100,
  Manual: false,
  Catalogs: false,
  Wait: false,
}
const searchModes = () => [
  ['economy', tr('Экономный'), tr('Только основной поиск')],
  ['balanced', tr('Сбалансированный'), tr('Уточнять спорные совпадения')],
  ['full', tr('Максимальный'), tr('Пробовать все варианты поиска')],
]
const unfinished = (item: LocalEntry) => item.Kind === 'job' && item.Complete < item.Total
const historyDate = (when: string) => new Date(when).toLocaleString(locale)
const icons = [ArrowRightLeft, Library, History, SettingsIcon]
const duration = (n: number) =>
  n ? `${Math.floor(n / 60000)}:${String(Math.floor(n / 1000) % 60).padStart(2, '0')}` : '—'
const number = (n: number) => n.toLocaleString(locale)
const unavailable = (t: Source) => t.available === false || !t.title || !t.artist

function coverPath(uri?: string) {
  return uri?.match(/^(?:(?:https:)?\/\/)?avatars\.yandex\.net\/(get-[\w-]+\/[\w-]+\/[\w-][\w.-]*)\/(?:%%|\d+x\d+|orig)$/)?.[1]
}

function Cover({ uri }: { uri?: string }) {
  const path = coverPath(uri)
  const [failed, setFailed] = useState(false)
  return (
    <div className="art">
      {path && !failed ? (
        <img alt="" decoding="async" src={`/covers/${path}`} onError={() => setFailed(true)} />
      ) : <Music2 />}
    </div>
  )
}

type ListRow = { t: Source; i: number }
type Covers = Record<string, string>

function useCoverLookup(rows: ListRow[], covers: Covers, merge: React.Dispatch<React.SetStateAction<Covers>>) {
  const ids = [...new Set(rows.filter(({ t }) => /^\d{1,20}$/.test(t.id) &&
    !coverPath(t.coverUri) && !(t.id in covers)).map(({ t }) => t.id))].slice(0, 40).join(',')
  useEffect(() => {
    if (!ids) return
    let active = true
    const timer = setTimeout(async () => {
      try {
        const fetched = await api.CoverURIs(ids.split(','))
        if (active) merge(old => ({ ...old, ...fetched }))
      } catch {
        // Keep the music-note placeholder when the catalog is offline.
      }
    }, 90)
    return () => { active = false; clearTimeout(timer) }
  }, [ids, merge])
}

function TrackInfo({ t, covers }: { t: Source; covers: Covers }) {
  const uri = coverPath(t.coverUri) ? t.coverUri : covers[t.id]
  return <>
    <Cover key={uri} uri={uri} />
    <div className="name">
      <strong title={t.title}>{t.title || tr('Без названия')}</strong>
      <small title={t.artist}>{unavailable(t) && <span className="unavailable">{tr('Недоступен ·')} </span>}{t.artist || tr('Исполнитель неизвестен')}</small>
    </div>
  </>
}

const trackHeight = 56

function LibraryWindow({ rows, picked, selection, covers, merge }: {
  rows: ListRow[]
  picked: Set<number>
  selection: (ids: Set<number>) => void
  covers: Covers
  merge: React.Dispatch<React.SetStateAction<Covers>>
}) {
  const root = useRef<HTMLDivElement>(null)
  const [range, setRange] = useState({ start: 0, end: 20 })
  useLayoutEffect(() => {
    const list = root.current!
    const viewport = list.closest<HTMLElement>('.scroll')!
    const measure = () => {
      const top = viewport.getBoundingClientRect().top - list.getBoundingClientRect().top
      const start = Math.max(0, Math.floor(top / trackHeight) - 6)
      const end = Math.ceil((top + viewport.clientHeight) / trackHeight) + 10
      setRange(old => old.start === start && old.end === end ? old : { start, end })
    }
    viewport.scrollTop = 0
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(viewport)
    observer.observe(list)
    viewport.addEventListener('scroll', measure, { passive: true })
    return () => {
      observer.disconnect()
      viewport.removeEventListener('scroll', measure)
    }
  }, [])
  const windowRows = rows.slice(range.start, range.end)
  useCoverLookup(windowRows, covers, merge)
  return (
    <div ref={root} className="libraryWindow" style={{ height: rows.length * trackHeight }}>
      <div style={{ transform: `translateY(${range.start * trackHeight}px)` }}>
        {windowRows.map(({ t }) => (
          <label key={t.order} className="row track" style={{ height: trackHeight }}>
            <input type="checkbox" checked={picked.has(t.order)} onChange={() => {
              const ids = new Set(picked)
              if (ids.has(t.order)) ids.delete(t.order)
              else ids.add(t.order)
              selection(ids)
            }} />
            <small className="position">{t.order}</small>
            <TrackInfo t={t} covers={covers} />
            <small className="album" title={t.album}>{t.album}</small>
            <small className="length">{duration(t.durationMs)}</small>
          </label>
        ))}
      </div>
    </div>
  )
}

function Mark({ spotify = false }: { spotify?: boolean }) {
  return (
    <img
      className={'mark' + (spotify ? ' spotify' : '')}
      draggable={false}
      alt=""
      src={spotify ? '/spotify.svg' : '/yandex-music.svg'}
    />
  )
}

function Route({
  phase = 'idle',
  count = 0,
  account = '',
  connect,
  restoring,
}: {
  phase?: 'idle' | 'moving' | 'done' | 'ready'
  count?: number
  account?: string
  connect?: () => void
  restoring?: boolean
}) {
  const path = 'M0 32 H183 L208 9 H272 L297 32 H480'
  return (
    <div className={'route ' + phase}>
      <div className="service">
        <Mark />
        <strong>{tr('Яндекс Музыка')}</strong>
        {connect && <small>{count ? tr('Загружено: {0}', number(count)) : tr('Источник')}</small>}
      </div>
      <div className="wire" aria-hidden="true">
        <svg viewBox="0 0 480 64" preserveAspectRatio="none">
          <path d={path} vectorEffect="non-scaling-stroke" />
        </svg>
        {phase === 'moving' && <i className="packet" />}
      </div>
      <div className="service">
        <Mark spotify />
        <strong>Spotify</strong>
        {connect &&
          (restoring ? <small>{tr('Проверяем вход…')}</small> : account ? (
            <small className="connected">
              <Check />
              <span title={account}>{account}</span>
            </small>
          ) : (
            <button onClick={connect} title={tr('Подключение необязательно. С ним доступен поиск по каталогу Spotify.')}>
              <Plus />
              {tr('Подключить')}
            </button>
          ))}
      </div>
    </div>
  )
}

const callbackURL = 'http://127.0.0.1:8888/callback'
const validClient = (id: string) => /^[0-9a-f]{32}$/i.test(id)

function SpotifySetup({ settings, back, submit }: {
  settings: Settings
  back: () => void
  submit: (settings: Settings) => void
}) {
  const [id, setID] = useState(settings.ClientID)
  const [remember, setRemember] = useState(!settings.SessionOnly)
  const [copyStatus, setCopyStatus] = useState('')
  async function copyAddress() {
    try {
      if (await window.runtime.ClipboardSetText(callbackURL) !== false) {
        setCopyStatus(tr('Адрес скопирован'))
        return
      }
    } catch { /* The address is also selectable. */ }
    setCopyStatus(tr('Выделите адрес и нажмите Ctrl+C.'))
  }
  return <form className="setup" onSubmit={event => {
    event.preventDefault()
    if (validClient(id)) submit({...settings, ClientID: id, SessionOnly: !remember})
  }}>
    <h2>{tr('Подключение Spotify')}</h2>
    <p>{tr('Для поиска по каталогу нужен Client ID — идентификатор приложения Spotify. В режиме Personal владельцу приложения нужен Premium.')}</p>
    <ol>
      <li>{tr('Откройте')} <button type="button" className="dashboardLink" onClick={() => window.runtime.BrowserOpenURL('https://developer.spotify.com/dashboard')}>Spotify Dashboard <ExternalLink /></button> {tr('и создайте приложение с доступом к Web API.')}</li>
      <li>{tr('В поле Redirect URI укажите')}
        <div className="callback"><code>{callbackURL}</code>
          <button type="button" aria-label={tr('Скопировать адрес')} title={tr('Скопировать адрес')} onClick={copyAddress}><Copy /></button>
        </div>
        <small role="status">{copyStatus}</small>
      </li>
      <li><label htmlFor="setupID">{tr('Сохраните приложение и вставьте его Client ID.')}</label>
        <div className="config">
          <input id="setupID" value={id} autoComplete="off" spellCheck={false} aria-describedby="setupHint"
            aria-invalid={!!id && !validClient(id)} placeholder={tr('Введите Client ID')} onChange={e => setID(e.target.value.trim())} />
        </div>
        <small id="setupHint" className={id && !validClient(id) ? 'outstanding' : ''}>{tr('Введите Client ID, не Client Secret. Формат: 32 символа, цифры и буквы A–F.')}</small>
      </li>
    </ol>
    <label className="remember"><input type="checkbox" checked={remember} onChange={e => setRemember(e.target.checked)} />
      {tr('Запоминать вход на этом компьютере')}</label>
    <p>{tr('Можно продолжить без Client ID. На шаге «Треки» выберите «Без входа» и проверьте найденные ссылки вручную.')}</p>
    <div className="row">
      <button type="button" onClick={back}>{tr('Назад')}</button>
      <button type="submit" className="primary" disabled={!validClient(id)}>{tr('Подключить Spotify')}<ArrowRight /></button>
    </div>
  </form>
}

const searching = 'spotify-search'
const initialSearch = {
  Index: -1, Auto: 0, Review: 0, Missing: 0, Calls: 0, Hits: 0, Seconds: 0, Refining: false,
  Restored: 0, Pending: 0,
}

type SpotifyWait = { until: number; quota: boolean }

function remainingTime(seconds: number) {
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  return [hours || null, minutes, seconds % 60].filter(v => v !== null)
    .map(v => String(v).padStart(2, '0')).join(':')
}

function SearchProgress({ stats, tracks, wait, budget, budgetReached, paused, resume, review, stop, retryAt }: {
  retryAt: number
  stop: () => Promise<void>
  stats: typeof initialSearch
  tracks: Source[]
  wait: SpotifyWait | null
  budget: number
  budgetReached: boolean
  paused: boolean
  resume: () => void
  review: () => void
}) {
  const [stopping, setStopping] = useState(false)
  const [failure, setFailure] = useState('')
  const [now, setNow] = useState(Date.now)
  const until = paused ? 0 : wait?.until || 0
  useEffect(() => {
    if (!until) return
    setNow(Date.now())
    const timer = window.setInterval(() => {
      setNow(Date.now())
      if (Date.now() >= until) window.clearInterval(timer)
    }, 1000)
    return () => window.clearInterval(timer)
  }, [until])
  const seconds = Math.max(0, Math.ceil((until - now) / 1000))
  const waiting = seconds > 0
  const current = tracks[stats.Index]
  const done = stats.Auto + stats.Review + stats.Missing
  const title = budgetReached ? tr('Достигнут лимит запуска') : paused ? tr('Поиск приостановлен')
    : waiting ? tr('Ждём повторного запроса') : stats.Refining ? tr('Уточняем совпадения') : tr('Ищем записи в Spotify')
  const percent = Math.floor(100 * done / Math.max(1, tracks.length))
  const eta = stats.Seconds < 60 ? tr('меньше минуты') : stats.Seconds < 3600
    ? tr('около {0} мин', Math.round(stats.Seconds / 60))
    : tr('около {0} ч {1} мин', Math.floor(stats.Seconds / 3600), Math.floor(stats.Seconds / 60) % 60)
  return (
    <>
      <Route phase={paused || waiting ? 'idle' : 'moving'} />
      <h2 role="status">{title}</h2>
      <div className="now">
        {paused ? tr('Прогресс сохранён в истории TunePort') : waiting ? (
          <div className="waitClock">
            {wait?.quota ? tr('Квота Spotify исчерпана') : tr('Spotify ограничил частоту запросов')}
            <strong role="timer">{remainingTime(seconds)}</strong>
          </div>
        ) : current ? (
          <>
            <Cover key={current.coverUri} uri={current.coverUri} />
            <div className="name">
              <strong>{current.title || tr('Без названия')}</strong>
              <small>{current.artist || tr('Исполнитель неизвестен')}</small>
            </div>
          </>
        ) : tr('Готовим коллекцию…')}
      </div>
      <progress aria-label={tr('Обработано треков')} value={done} max={Math.max(1, tracks.length)} />
      <div className="searchNumbers">
        <strong>{number(done)} {tr('из')} {number(tracks.length)}</strong>
        {!paused && !waiting && <span>{stats.Seconds > 0 ? tr('Осталось {0}', eta) : tr('Оцениваем время…')}</span>}
        <strong>{done && !percent ? '<1' : percent}%</strong>
      </div>
      <div className="matchStats">
        <div><strong>{number(stats.Auto)}</strong>{tr('Автовыбор')}</div>
        <div><strong>{number(stats.Review)}</strong>{tr('На проверку')}</div>
        <div><strong>{number(stats.Missing)}</strong>{tr('Не найдены')}</div>
      </div>
      <div className="searchDetails">
        {!paused && !waiting && !failure && <small>{tr('После поиска вы сможете проверить версии до переноса.')}</small>}
        <small title={tr('Лимит на один запуск задаётся в настройках TunePort')}>
          {tr('Запросы:')} {number(stats.Calls)} {tr('из')} {number(budget)} {tr('· Из кэша:')} {number(stats.Hits)}
        </small>
        {(stats.Restored > 0 || stats.Pending > 0) && <small>
          {[stats.Restored > 0 && tr('Из истории: {0}', number(stats.Restored)), stats.Pending > 0 && tr('Ждут уточнения: {0}', number(stats.Pending))].filter(Boolean).join(' · ')}
        </small>}
        {waiting && <p>{tr('Повторим запрос автоматически')} {new Date(until).toLocaleString(locale)}{tr('. Можно остановить ожидание.')}</p>}
        {budgetReached && <p>{retryAt ? <>
          {tr('Spotify ограничил поиск до')} {new Date(retryAt).toLocaleString(locale)}
        </> : <>{tr('Это лимит TunePort. Можно сразу продолжить поиск. Лимит следующего запуска:')} {number(budget)}.</>}</p>}
        {!paused && failure && <p role="alert">{message(failure)}</p>}
      </div>
      <div className="row">
        {paused ? (
          <>
            <button onClick={review}>{done ? tr('К результатам') : tr('Назад')}</button>
            <button className="primary" disabled={!!retryAt} onClick={resume}><Play />{tr('Продолжить')}</button>
          </>
        ) : (
          <button className="soft" disabled={stopping} onClick={async () => {
            setStopping(true)
            try {
              await stop()
            } catch (e) {
              setFailure(String(e))
              setStopping(false)
            }
          }}>
            <Pause />{stopping ? tr('Останавливаем…') : waiting ? tr('Остановить ожидание') : current ? tr('Приостановить') : tr('Отменить')}
          </button>
        )}
      </div>
    </>
  )
}

function releaseDate(date?: string) {
  // Spotify may give only the year or month. Preserve that precision.
  if (!date || !/^\d{4}(-\d{2}(-\d{2})?)?$/.test(date)) return ''
  return language === 'en' ? date : date.split('-').reverse().join('.')
}

function VersionInfo({ candidate, index, source }: { candidate: Candidate; index: number; source?: Source }) {
  const { track, origin } = candidate
  const artists = track.artists?.map(a => a.name).join(', ')
  const date = releaseDate(track.album?.release_date)
  const details = [date, track.duration_ms ? duration(track.duration_ms) : '', origin === 'Kworb' ? 'Kworb' : ''].filter(Boolean).join(' · ')
  const delta = source?.durationMs && track.duration_ms ? Math.round((track.duration_ms - source.durationMs) / 1000) : 0
  const difference = (value?: string, original?: string) =>
    value && original && value.toLowerCase() !== original.toLowerCase() ? 'different' : undefined
  if (origin === 'ListenBrainz' || origin === 'pasted') return <span className="versionInfo">
    <strong>{origin === 'pasted' ? tr('Ссылка {0} · Вручную', index + 1) : tr('Ссылка {0} · ListenBrainz', index + 1)}</strong>
    <small>{origin === 'pasted' ? tr('Ссылка не проверена') : tr('Название и исполнитель неизвестны')}</small>
  </span>
  return <span className="versionInfo">
    <strong className={difference(track.name, source?.title)}>{track.name}</strong>
    <span className={difference(artists, source?.artist)}>{artists}</span>
    <small>
      <span className={difference(track.album?.name, source?.album)}>{track.album?.name}</span>
      {track.album?.name && details && ' · '}{details}
      {!!delta && <span className="different">{tr(' ({0}{1} с)', delta > 0 ? '+' : '−', Math.abs(delta))}</span>}
    </small>
  </span>
}

function Comparison({ result, chosen, decide, remaining, exitQueue }: {
  result: Result
  chosen: string
  decide: (id: string) => void
  remaining: number
  exitQueue: () => void
}) {
  const variants = result.candidates || []
  const [index, preview] = useState(Math.max(0, variants.findIndex(c => c.track.id === chosen)))
  const panel = useRef<HTMLDivElement>(null)
  useEffect(() => {
    panel.current?.focus({ preventScroll: true })
    const active = panel.current?.querySelector<HTMLElement>('.variant.active')
    if (active?.parentElement) active.parentElement.scrollTop = active.offsetTop - active.parentElement.offsetTop
    panel.current?.scrollIntoView({ block: 'start' })
  }, [])
  const c = variants[index]
  const t = result.source
  const v = c?.track
  const move = (step: number) => {
    const next = Math.max(0, Math.min(variants.length - 1, index + step))
    preview(next)
    panel.current?.focus({ preventScroll: true })
    panel.current?.querySelectorAll('.variant')[next]?.scrollIntoView({block:'nearest'})
  }
  return (
    <div className="comparison" ref={panel} tabIndex={-1} aria-label={tr('Сравнение записей')}
      onKeyDown={e => {
        if (e.altKey || e.ctrlKey || e.metaKey || e.repeat) return
        if (e.key === 'ArrowLeft' && c) move(-1)
        else if (e.key === 'ArrowRight' && c) move(1)
        else if (e.target !== e.currentTarget) return
        else if (e.key === 'Enter' && c) decide(v.id)
        else if (e.key === 'Delete') decide('')
        else return
        e.preventDefault()
      }}>
      {remaining > 0 && <div className="queueProgress row">
        <small role="status">{tr('Осталось проверить: {0}', number(remaining))}</small>
        <button onClick={exitQueue}>{tr('Показать все треки')}</button>
      </div>}
      <div className="versionNav">
        <div>
          <strong><Mark />{tr('Яндекс Музыка')}</strong>
          <div className="versionInfo original">
            <strong>{t.title || tr('Без названия')}</strong>
            <span>{t.artist}</span>
            <small>{[t.album, duration(t.durationMs)].filter(Boolean).join(' · ')}</small>
          </div>
        </div>
        <div>
          <strong><Mark spotify />Spotify · {variants.length}</strong>
          <div className="variants">
            {variants.map((item, n) => <div key={item.track.id} className={'variant' + (n === index ? ' active' : '')}>
              <button className="inspect" aria-pressed={n === index} onClick={() => move(n - index)}>
                <span className="versionNumber">{n + 1}{item.track.id === chosen && <Check aria-label={tr('Выбрано')} />}</span>
                <VersionInfo candidate={item} index={n} source={t} />
              </button>
              <button title={tr('Открыть в Spotify')} aria-label={tr('Открыть в Spotify') + ` · ${n + 1}`}
                onClick={() => api.OpenTrack(item.track.id)}><ExternalLink /></button>
            </div>)}
          </div>
        </div>
      </div>
      <small className="reason">{c?.origin === 'ListenBrainz' ? tr('Откройте ссылку в Spotify и сравните запись с оригиналом из Яндекса.') :
        c?.origin === 'pasted' ? tr('Ссылка не проверена') : c?.origin === 'Kworb' ? message(result.note) :
        c?.rating.Reasons?.map(message).join(' · ') || message(result.note) || (!c ? tr('Нет вариантов. Найдите трек и вставьте ссылку ниже.') :
          result.status === 'auto' && !index ? tr('Уверенное совпадение') : tr('Проверьте версию записи'))}</small>
      <div className="decision row">
        {c && <button className="primary" onClick={() => decide(v.id)}><Check />{v.id === chosen ? tr('Уже выбран') :
          variants.length > 1 ? tr('Выбрать №{0}', index + 1) : tr('Выбрать')} · Enter</button>}
        {c && (c.origin === 'ListenBrainz' || c.origin === 'Kworb' || c.origin === 'pasted') &&
          <button onClick={() => api.OpenTrack(v.id)}><ExternalLink />{tr('Проверить в Spotify')}</button>}
        <button onClick={() => decide('')}>{chosen ? tr('Снять выбор') : tr('Пропустить')} · Del</button>
      </div>
    </div>
  )
}

function WindowBar({ close, blocked }: { close: () => void; blocked: boolean }) {
  const [maximized, setMaximized] = useState(false)
  useEffect(() => {
    const update = () => window.runtime?.WindowIsMaximised?.().then(setMaximized)
    update()
    window.addEventListener('resize', update)
    return () => window.removeEventListener('resize', update)
  }, [])
  return (
    <div className="windowBar" inert={blocked}>
      <button title={tr('Свернуть окно')} onClick={() => window.runtime.WindowMinimise()}>
        <Minus />
      </button>
      <button
        title={maximized ? tr('Восстановить окно') : tr('Развернуть окно')}
        onClick={() => window.runtime.WindowToggleMaximise()}
      >
        {maximized ? <Copy /> : <Square />}
      </button>
      <button title={tr('Закрыть')} onClick={close}>
        <X />
      </button>
    </div>
  )
}

const validBudget = (n: number) => Number.isInteger(n) && n >= 2 && n <= 20000

function Options({ s, update, preferences = false }: {
  s: Settings; update: (v: Partial<Settings>) => void; preferences?: boolean
}) {
  const invalid = !validBudget(s.Budget)
  const [expanded, expand] = useState(!preferences || invalid)
  return (
    <div className="options">
      <div className="modes">
        {searchModes().map(([id, title, desc]) => (
          <button key={id} aria-pressed={s.Mode === id} className={s.Mode === id ? 'selected' : ''} onClick={() => update({ Mode: id })}>
            {title}
            <small>{desc}</small>
          </button>
        ))}
      </div>
      <label>
        {tr('Проверять даже уверенные совпадения')}
        <input type="checkbox" checked={s.Manual} onChange={(e) => update({ Manual: e.target.checked })} />
      </label>
      {preferences && <button className="moreOptions" aria-expanded={expanded} onClick={() => expand(!expanded)}>
        <ChevronRight />{tr('Расширенные настройки')}
        <small>{invalid ? tr('Проверьте лимит') : tr('Лимит запросов: {0}', number(s.Budget))}</small>
      </button>}
      {expanded && <div className="searchLimits">
      <label>
        {tr('Запросов к Spotify за запуск')}
        <input
          aria-label={tr('Бюджет запросов')}
          aria-invalid={invalid}
          aria-describedby="budgetHint"
          type="number"
          min="2"
          max="20000"
          value={s.Budget || ''}
          onChange={(e) => update({ Budget: Number(e.target.value) })}
        />
      </label>
      <small id="budgetHint" className={invalid ? 'outstanding' : ''}>
        {invalid ? tr('Укажите целое число от 2 до 20 000.') :
          tr('При достижении лимита поиск приостановится. Его можно продолжить из истории.')}
      </small>
      <label>
        {tr('Автоматически продолжать после ограничения Spotify')}
        <input type="checkbox" checked={s.Wait} onChange={(e) => update({ Wait: e.target.checked })} />
      </label>
      <small>{tr('Spotify может временно остановить поиск раньше вашего лимита. Для автоматического продолжения оставьте TunePort открытым.')}</small>
      <label>
        {tr('Отправлять спорные названия и исполнителей в Deezer и iTunes')}
        <input
          type="checkbox"
          disabled={s.Mode === 'economy'}
          checked={s.Mode !== 'economy' && s.Catalogs}
          onChange={(e) => update({ Catalogs: e.target.checked })}
        />
      </label>
      {s.Mode === 'economy' && <small>{tr('В экономном режиме дополнительные каталоги не используются.')}</small>}
      </div>}
    </div>
  )
}

const describeData = () => ({
  collection: [tr('Коллекция'), tr('Последний импорт и выделение треков. Новый импорт заменяет этот список.'),
    tr('Удалить коллекцию с этого компьютера? Исходный файл, плейлист и записи истории сохранятся.')],
  covers: [tr('Обложки'), tr('Миниатюры используются до 7 дней. После этого они могут оставаться на диске.'),
    tr('Для повторной загрузки обложек потребуется интернет. Коллекции сохранятся.')],
  cache: [tr('Кэш каталогов'), tr('Ответы каталогов используются до 24 часов. После этого они могут оставаться на диске.'),
    tr('Следующий поиск может потребовать больше запросов. Очистка не снимает ограничение Spotify.')],
  history: [tr('Локальная история'), tr('Поиски, проверки и списки для буфера обмена на этом компьютере.'),
    tr('Все локальные списки, черновики и точки продолжения будут удалены. Изменения в Spotify и журнал отката сохранятся.')],
  decisions: [tr('Запомненные совпадения'), tr('Ручные решения для подключённого аккаунта Spotify.'),
    tr('Новые поиски больше не будут учитывать эти решения. Результаты в истории сохранятся.')],
})
const size = (bytes: number) => {
  const unit = bytes >= 1048576 ? 2 : bytes >= 1024 ? 1 : 0
  const units = language === 'en' ? ['B', 'KiB', 'MiB'] : ['Б', 'КБ', 'МБ']
  return `${(bytes / 1024 ** unit).toLocaleString(locale, { maximumFractionDigits: 1 })} ${units[unit]}`
}

const Licenses = lazy(() => import('./licenses'))

function App() {
  const [languageChoice, setLanguageChoice] = useState(preference)
  useEffect(() => {
    document.documentElement.lang = language
    api?.SetLanguage?.(language)
  }, [languageChoice])
  const sections = [tr('Перенос'), tr('Коллекция'), tr('История'), tr('Настройки')]
  const historyKinds = { job: tr('Поиск'), review: tr('Проверка'), copy: tr('Буфер обмена') }
  const steps = [tr('Сервисы'), tr('Треки'), tr('Проверка')]
  const dataDescriptions = describeData()
  const [collapsed, collapse] = useState(localStorage.sidebar === 'hidden' || window.innerWidth <= 880)
  useEffect(() => {
    const narrow = window.matchMedia('(max-width:880px)')
    const adapt = () => collapse(narrow.matches || localStorage.sidebar === 'hidden')
    narrow.addEventListener('change', adapt)
    return () => narrow.removeEventListener('change', adapt)
  }, [])
  const [page, setPage] = useState(0),
    [step, setStep] = useState(0)
  const [s, setS] = useState(defaults),
    [advanced, toggle] = useState(false)
  const [account, login] = useState(''),
    [source, setSource] = useState<Source[]>([])
  const [restoreError, setRestoreError] = useState('')
  const [storedLogin,setStoredLogin] = useState(false)
  const [restoring, setRestoring] = useState(true)
  const [loadingCollection, setLoadingCollection] = useState(true)
  const [previousPick, setPreviousPick] = useState<Set<number> | null>(null)
  const listSearch = useRef<HTMLInputElement>(null)
  const [recovered, setRecovered] = useState(false)
  const libraryID = useRef('')
  const pickSequence = useRef(0)
  const [picked, pick] = useState(new Set<number>()),
    [link, setLink] = useState('')
  const [query, filter] = useState(''),
    [offset, paginate] = useState(0)
  const [busy, setBusy] = useState(''),
    [error, warn] = useState('')
  const [progress, tick] = useState({ done: 0, calls: 0, label: '', total: 0 })
  const [stats, setStats] = useState(initialSearch)
  const [spotifyWait, setSpotifyWait] = useState<SpotifyWait | null>(null)
  const [state, setState] = useState<SearchState | null>(null),
    [choices, choose] = useState<string[]>([])
  const [marks, setMarks] = useState<ReviewMark[]>([])
  const savingReview = useRef(Promise.resolve())
  const writingReview = useRef(false)
  const unsaved = useRef<null | (() => Promise<void>)>(null)
  const revision = useRef(0)
  const pendingPaste = useRef<null | { index: number; choices: string[]; marks: ReviewMark[]; duplicates: boolean; detached: boolean }>(null)
  const [pasting, setPasting] = useState(false)
  const operation = useRef<AbortController | null>(null)
  const [saveError, setSaveError] = useState('')
  const [history, setHistory] = useState<Transfer[]>([]),
    [finished, finish] = useState<Transfer | null>(null)
  const [local, setLocal] = useState<LocalEntry[]>([])
  const [spotifyHistory, setSpotifyHistory] = useState(false)
  const [historyQuery, setHistoryQuery] = useState('')
  const [historyKind, setHistoryKind] = useState('all')
  const [undoOnly, setUndoOnly] = useState(false)
  const [historyLoading, setHistoryLoading] = useState(false)
  const [historyOffset,setHistoryOffset] = useState(0)
  const historySize = 60
  const dateLabels = useMemo(() => {
    const format = new Intl.DateTimeFormat(locale, {dateStyle:'short',timeStyle:'medium'})
    return new Map(local.map(item => {
      const date = new Date(item.When)
      return [item.ID, isNaN(date.getTime()) ? item.When : format.format(date)]
    }))
  }, [local,languageChoice])
  const localMatches = useMemo(() => {
    const needle = historyQuery.toLowerCase().trim()
    return local.filter(item => {
      if (historyKind === 'partial' ? !unfinished(item) :
        historyKind === 'complete' ? item.Kind !== 'job' || unfinished(item) :
        historyKind !== 'all' && item.Kind !== historyKind) return false
      return !needle || `${item.Title} ${dateLabels.get(item.ID)}`.toLowerCase().includes(needle)
    })
  }, [local, historyQuery, historyKind, dateLabels])
  const pendingWrite = history.some(h => h.Pending?.length)
  const transfers = undoOnly ? history.filter(h => h.Added?.length || h.Pending?.length) : history
  const historyCount = spotifyHistory ? transfers.length : localMatches.length
  const historyStart = Math.min(historyOffset, Math.max(0, Math.floor((historyCount-1)/historySize)*historySize))
  useLayoutEffect(() => setHistoryOffset(0), [historyQuery,historyKind,spotifyHistory,undoOnly,page])
  const [copiedEntry, setCopiedEntry] = useState('')
  useEffect(() => {
    if (!copiedEntry) return
    const timer = window.setTimeout(() => setCopiedEntry(''), 3500)
    return () => window.clearTimeout(timer)
  }, [copiedEntry])
  const [deleting, setDeleting] = useState('')
  const [settingsTab, setSettingsTab] = useState(0)
  useEffect(() => {
    if (page !== 3 || settingsTab !== 0 || account || restoring) return
    let active = true
    api.HasSavedLogin().then(value => {if (active) setStoredLogin(value)})
      .catch(e => {if (active) warn(String(e))})
    return () => {active = false}
  },[page, settingsTab,account,restoring,busy])
  const [usage, setUsage] = useState<DataUsage | null>(null)
  const [purge, setPurge] = useState<DataKind | null>(null)
  const [savedSettings, setSavedSettings] = useState(false)
  const [release, setRelease] = useState<UpdateResult | { Status: 'idle' | 'checking' }>({ Status: 'idle' })
  async function checkUpdates() {
    if (!api || release.Status === 'checking') return
    setRelease({ Status: 'checking' })
    try {
      setRelease(await api.CheckForUpdates(version))
    } catch {
      setRelease({ Status: 'failed' })
    }
  }
  const [savedValues, setSavedValues] = useState(defaults)
  const changed = (Object.keys(defaults) as (keyof Settings)[]).some(key => s[key] !== savedValues[key])
  const invalidClient = !!s.ClientID && !validClient(s.ClientID)
  const [dialog, setDialog] = useState(''),
    [reviewFilter, setReviewFilter] = useState('all')
  const opener = useRef<HTMLElement | null>(null)
  const modal = useRef<HTMLDivElement>(null)
  const scroll = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const root = modal.current
    if (!root) return
    const heading = root.querySelector('h2')
    if (heading) {
      heading.id = 'dialog-title'
      root.setAttribute('aria-labelledby',heading.id)
    }
    const controls = () => [...root.querySelectorAll<HTMLElement>('button:enabled,input:enabled,a[href],select:enabled,textarea:enabled,[tabindex="0"]')]
      .filter(el => el.tabIndex >= 0 && el.getClientRects().length > 0)
    if (!root.contains(document.activeElement)) (controls()[0] || root).focus({preventScroll:true})
    const cycle = (event: KeyboardEvent) => {
      if (event.key !== 'Tab') return
      const items = controls()
      const index = items.indexOf(document.activeElement as HTMLElement)
      if (index < 0 || (event.shiftKey ? index === 0 : index === items.length-1)) {
        event.preventDefault()
        const target = event.shiftKey ? items[items.length-1] : items[0]
        const nextControl = target || root
        nextControl.focus()
      }
    }
    document.addEventListener('keydown',cycle)
    return () => document.removeEventListener('keydown',cycle)
  },[dialog,busy])
  function confirm(name: string) {
    if (name && !dialog) opener.current = document.activeElement as HTMLElement | null
    setDialog(name)
  }
  useEffect(() => {
    if (!dialog || busy) {
      if (!busy && opener.current) {
        opener.current.focus({preventScroll: true})
        opener.current = null
      }
      return
    }
    if (dialog === 'paused') return
    const dismiss = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setDialog('')
    }
    window.addEventListener('keydown', dismiss)
    return () => window.removeEventListener('keydown', dismiss)
  }, [dialog, busy])
  const [provider, setProvider] = useState('all')
  const [tab, setTab] = useState('link')
  const [archiveRepeats, setArchiveRepeats] = useState(false)
  const [exportPath, setExportPath] = useState('')
  useEffect(() => {
    if (!exportPath || busy) return
    const timer = window.setTimeout(() => setExportPath(''), 8000)
    return () => window.clearTimeout(timer)
  }, [exportPath, busy])
  const [duplicates, setDuplicates] = useState(false)
  const [copied, setCopied] = useState(0)
  const summary = page === 0 && (!!finished || copied > 0)
  const [recopied, setRecopied] = useState(false)
  const [edit, setEdit] = useState(-1)
  const [address, setAddress] = useState('')
  const [linkError, setLinkError] = useState('')
  useEffect(() => {
    setCopied(0)
    setRecopied(false)
  }, [choices, duplicates])
  const update = (v: Partial<Settings>) => {
    setSavedSettings(false)
    setS((old) => ({ ...old, ...v }))
  }
  useEffect(() => {
    if (page !== 3 || !settingsTab) return
    let active = true
    setUsage(null)
    api.DataUsage(s.ClientID).then(value => { if (active) setUsage(value) })
      .catch(e => { if (active) warn(String(e)) })
    return () => { active = false }
  }, [page, settingsTab, s.ClientID, account])
  useEffect(() => {
    if (!api) return
    api.LoadCollection().then(collection => {
      if (collection) showCollection(collection)
    }).catch(e => warn(String(e))).finally(() => setLoadingCollection(false))
    api.Settings().then(async settings => {
      setS(settings)
      setSavedValues(settings)
      setDuplicates(!!settings.KeepDuplicates)
      if (!settings.SessionOnly && settings.ClientID) await restoreSession()
    }).catch(e => warn(String(e))).finally(() => setRestoring(false))
    const expired = window.runtime.EventsOn('spotify-expired', () => {
      login('')
      setHistory([])
      warn(tr('Доступ Spotify истёк. Войдите снова, чтобы продолжить.'))
    })
    const a = window.runtime.EventsOn('progress', (done: number, calls: number, label: string) =>
      tick((p) => ({ ...p, done, calls, label })),
    )
    const b = window.runtime.EventsOn('spotify-wait', (until: number, quota: boolean) => setSpotifyWait({ until, quota }))
    const archive = window.runtime.EventsOn('archive-progress', (done: number, total: number) =>
      tick({ done, total, calls: 0, label: tr('Получаем сведения о треках из каталога Яндекса') }))
    const free = window.runtime.EventsOn('free-progress', (done: number, total: number) =>
      tick({ done, total, calls: 0, label: tr('Ищем ссылки в ListenBrainz') }))
    const charts = window.runtime.EventsOn('charts-progress', (done: number, total: number) =>
      tick({ done, total, calls: 0, label: total ? tr('Проверяем исполнителей в чартах Kworb') : tr('Загружаем список исполнителей Kworb') }))
    const c = window.runtime.EventsOn('search-progress', (value: typeof initialSearch) => {
      setStats(value)
      setSpotifyWait(null)
    })
    return () => {
      a()
      b()
      c()
      expired()
      archive()
      free()
      charts()
    }
  }, [])
  useEffect(() => {
    if (!account || restoring) return
    let active = true
    if (page === 2 && account && !restoring) {
      setHistory([])
      setHistoryLoading(true)
      api.History().then(items => { if (active) setHistory(items || []) })
        .catch(e => { if (active) warn(String(e)) })
        .finally(() => { if (active) setHistoryLoading(false) })
    }
    const id = state?.saved?.ID
    if (id && state?.saved?.Source && !state.saved.Resume) {
      api.CanResume(id).then(ok => {
        if (ok && active) setState(old => old?.saved?.ID === id ? { ...old, saved: { ...old.saved, Resume: true } } : old)
      }).catch(e => { if (active) warn(String(e)) })
    }
    return () => { active = false }
  }, [account, restoring, page, state?.saved?.ID])
  const [scope, setScope] = useState('all')
  const [sort, setSort] = useState('order')
  function resetList() {
    setScope('all')
    setSort('order')
    setEdit(-1)
    filter('')
    paginate(0)
    setReviewFilter('all')
    setProvider('all')
  }
  function go(n: number) {
    revision.current++
    setPurge(null)
    setSettingsTab(0)
    setSavedSettings(false)
    setDeleting('')
    setCopiedEntry('')
    setExportPath('')
    setPage(n)
    resetList()
    warn('')
  }
  function next(n: number) {
    go(0)
    setStep(n)
  }
  function clearResults() {
    revision.current++
    setMarks([])
    setState(null)
    choose([])
    finish(null)
    setStep(0)
  }
  async function stop() {
    const current = operation.current
    if (!current || current.signal.aborted) return
    current.abort()
    await api.Cancel()
  }
  async function run(title: string, fn: (signal: AbortSignal) => Promise<void>, total = 0) {
    if (busy || operation.current) return
    const current = new AbortController()
    operation.current = current
    revision.current++
    confirm('')
    warn('')
    setBusy(title)
    setExportPath('')
    tick({ done: 0, calls: 0, total, label: '' })
    try {
      await savingReview.current
      if (current.signal.aborted) throw 'context canceled'
      if (unsaved.current) await unsaved.current()
      if (current.signal.aborted) throw 'context canceled'
      await fn(current.signal)
    } catch (e) {
      warn(String(e) === 'context canceled' ? tr('Операция остановлена') : String(e))
    } finally {
      operation.current = null
      setBusy('')
    }
  }
  function showCollection(collection: Collection | null) {
    if (collection?.SelectionLost) warn(tr('Коллекция открыта, но выделение восстановить не удалось. Выберите треки заново.'))
    const rows = collection?.Tracks || []
    libraryID.current = collection?.ID || ''
    pickSequence.current = 0
    setRecovered(!!collection?.Recovered)
    setSource(rows)
    setPreviousPick(null)
    setCovers(Object.fromEntries(rows.filter(t => coverPath(t.coverUri)).map(t => [t.id, t.coverUri!])))
    pick(new Set(collection?.Selected ?? rows.map(t => t.order)))
  }
  const load = (url: string, password?: string) =>
    run(tr('Загружаем коллекцию'), async () => {
      const collection = password === undefined ? await api.Import(url) : await api.ImportArchive(password, archiveRepeats)
      if (collection) {
        showCollection(collection)
        setLink('')
        setDuplicates(!!s.KeepDuplicates)
        clearResults()
        resetList()
      }
    })
  async function restoreSession() {
    try {
      const name = await api.RestoreSession()
      setRestoreError('')
      if (!name) return
      login(name)
      const job = state?.JobID || (state?.saved?.Source && state.saved.ID)
      if (job) await restoreLocal(job)
    } catch (e) {
      setRestoreError(String(e) === 'context canceled' ? tr('Восстановление входа отменено.') : String(e))
    }
  }
  const disconnect = () => run(tr('Отключаем Spotify'), async () => {
    await api.Disconnect()
    setStoredLogin(false)
    login('')
    setRestoreError('')
    setHistory([])
    clearResults()
  })
  const connect = () => {
    if (invalidClient) {
      go(3)
      document.getElementById('client')?.focus()
      return
    }
    if (!s.ClientID.trim()) {
      confirm('setup')
      return
    }
    signIn(s)
  }
  function signIn(settings: Settings) {
    if (!validBudget(settings.Budget)) {
      confirm('')
      go(3)
      setSettingsTab(1)
      warn(tr('Проверьте лимит запросов в расширенных настройках.'))
      return
    }
    run(tr('Подтвердите вход в браузере'), async signal => {
      await api.SaveSettings(settings)
      setS(settings)
      setSavedValues(settings)
      if (signal.aborted) throw 'context canceled'
      const name = await api.Connect(settings.ClientID)
      login(name)
      setRestoreError('')
      const job = state?.JobID || (state?.saved?.Source && state.saved.ID)
      clearResults()
      if (page === 2) {
        setLocal((await api.LocalHistory()) || [])
        go(2)
      } else if (job) {
        await restoreLocal(job)
      } else next(source.length ? 1 : 0)
    })
  }
  const reviewing = page === 0 && step === 2
  const selected = () => (reviewing && state?.saved?.Source) || source.filter(t => picked.has(t.order))
  const selectedCount = reviewing && state?.saved?.Source ? state.saved.Source.length : picked.size
  const progressTracks = useMemo(() => busy === searching || dialog === 'paused' ? selected() : [],
    [busy, dialog, reviewing, state?.saved?.Source, source, picked])
  const queryKeys = useMemo(() => {
    if (!account) return []
    const clean = (value: string) => (value || '').replace(/["\s]+/g, ' ').trim()
    return source.map(track => {
      const title = clean(track.title), artist = clean(track.artist)
      return title && artist ? `${title} ${artist}` : ''
    })
  }, [source,account])
  const primaryQueries = useMemo(() => {
    if (!account || !(page === 1 || page === 0 && step === 1)) return 0
    const queries = new Set<string>()
    for (const order of picked) {
      const key = queryKeys[order-1]
      if (key) queries.add(key)
    }
    return queries.size
  }, [queryKeys,picked,account,page,step])
  const results = state?.Rows ?? []
  const reviewID = state?.ReviewID || state?.JobID || (state?.saved?.ID.startsWith('copy-') ? '' : state?.saved?.ID) || ''
  const freeResults = useMemo(() => results.some(r => r.chartsChecked || r.note?.includes('ListenBrainz') ||
    r.candidates?.some(c => c.origin === 'ListenBrainz' || c.origin === 'Kworb')), [state?.Rows])
  const { missingCharts, chartHits, listenHits, pastedHits } = useMemo(() => ({
    missingCharts: results.filter(r => !r.pending && !r.chartsChecked && !r.candidates?.length && !r.unavailable?.length).length,
    chartHits: results.filter(r => r.candidates?.some(c => c.origin === 'Kworb')).length,
    listenHits: results.filter(r => r.candidates?.some(c => c.origin === 'ListenBrainz')).length,
    pastedHits: results.filter(r => r.candidates?.some(c => c.origin === 'pasted')).length,
  }), [state?.Rows])
  const bulkAllowed = state?.offline && !state.saved?.Source && !state.saved?.ID?.startsWith('copy-') && listenHits + chartHits > 0
  const undoCount = bulkAllowed ? marks.filter(undoable).length : 0
  const bulkCount = summary ? marks.filter(m => undoable(m) || m === 'bulk').length : 0
  const categories = useMemo(() => results.map((r, i) =>
    r.pending ? 'pending' : !r.candidates?.length ? 'missing' : choices[i] ? 'chosen' : 'undecided'
  ), [state?.Rows, choices])
  const missing = categories.filter(c => c === 'missing').length
  const undecided = categories.filter(c => c === 'undecided').length
  const needsChoice = useMemo(() => categories.map((kind, i) => kind === 'undecided' && marks[i] !== 'skip'), [categories, marks])
  const toReview = useMemo(() => needsChoice.reduce((sum, needed) => sum + Number(needed), 0), [needsChoice])
  function findMissing() {
    run(tr('Дополняем список из чартов'), async () => {
      const rows = await api.FindMissing()
      setState(old => old && { ...old, Rows: rows })
      resetList()
      if (rows.some(r => r.candidates?.some(c => c.origin === 'Kworb'))) setProvider('Kworb')
    })
  }
  const accepted = useMemo(() => choices.filter(Boolean), [choices])
  const chosen = useMemo(() => new Set(accepted).size, [accepted])
  const totalLinks = duplicates ? accepted.length : chosen
  const pending = state ? Math.max(0, (state.offline && !state.saved?.Source ? results.length : selectedCount) - state.Complete) : 0
  const totalPositions = (state?.Complete ?? 0) + pending
  const autoPicked = summary ? results.filter((r, i) =>
    r.status === 'auto' && !!choices[i] && r.candidates?.[0]?.track.id === choices[i]).length : 0
  const selectedPercent = accepted.length * 100 / Math.max(1, totalPositions)
  const selectionLabel = selectedPercent > 0 && selectedPercent < 0.1 ? `<${number(0.1)}%` :
    selectedPercent < 100 && selectedPercent > 99.9 ? `>${number(99.9)}%` :
    `${selectedPercent.toLocaleString(locale, { maximumFractionDigits: 1 })}%`
  function returnToReview(group?: 'undecided' | 'missing' | 'todo' | 'skipped') {
    finish(null)
    setCopied(0)
    setRecopied(false)
    setExportPath('')
    if (group) reviewGroup(group)
  }
  const needsLogin = !!(state?.offline && state.saved?.Source && !state.saved.Resume && pending)
  const [quotaUntil, setQuotaUntil] = useState(0)
  const deadline = Date.parse(state?.RetryAt || (state?.offline && state.saved?.SearchAfter) || '')
  useEffect(() => {
    const remaining = deadline - Date.now()
    if (!(remaining > 0)) {
      setQuotaUntil(0)
      return
    }
    setQuotaUntil(deadline)
    const timer = setTimeout(() => setQuotaUntil(0), remaining)
    return () => clearTimeout(timer)
  }, [deadline])
  const hasPasted = results.some((r, i) =>
    r.candidates?.some((c) => c.origin === 'pasted' && choices[i] === c.track.id),
  )
  function review(file: boolean, free = false) {
    run(free ? tr('Ищем ссылки без входа') : tr('Открываем список'), async () => {
      const view = free ? await api.FreeSearch(selected()) : await api.Review(file ? [] : selected())
      const rows = view?.Rows
      if (!view || !rows?.length) return
      setMarks(rows.map(r => r.status === 'skipped' ? 'skip' : ''))
      setDuplicates(!!s.KeepDuplicates)
      finish(null)
      setState({
        ReviewID: view.ID,
        Rows: rows,
        Complete: rows.filter((r) => !r.pending).length,
        Calls: 0,
        Hits: 0,
        Notice: '',
        offline: true,
      })
      choose(
        rows.map((r) =>
          !r.pending && ['auto', 'manual'].includes(r.status) ? r.candidates?.[0]?.track.id || '' : '',
        ),
      )
      next(2)
    })
  }
  function output(kind: 'copy' | 'txt' | 'draft' | 'missing' | 'undecided') {
    run(kind === 'copy' ? tr('Копируем ссылки') : tr('Сохраняем файл'), async () => {
      setExportPath('')
      const path = await api.Output(kind, choices, duplicates, marks)
      if (kind === 'copy') {
        setRecopied(copied > 0)
        setCopied(totalLinks)
      } else setExportPath(path)
    })
  }
  function saveReview(updated: string[], nextMarks: ReviewMark[], keep: boolean) {
    if (pendingPaste.current) {
      Object.assign(pendingPaste.current, { choices: updated, marks: nextMarks, duplicates: keep })
    }
    choose(updated)
    setMarks(nextMarks)
    // Each snapshot includes all earlier edits. Keep only the newest waiting
    // snapshot while a write is in flight. run() drains this before switching.
    const save = async () => {
      await api.SaveReview(updated, keep, nextMarks, reviewID)
      if (unsaved.current === save) {
        unsaved.current = null
        setSaveError('')
      }
    }
    unsaved.current = save
    if (writingReview.current) return
    writingReview.current = true
    savingReview.current = drainReview()
  }
  async function drainReview() {
    try {
      while (unsaved.current) {
        const write = unsaved.current
        try {
          await write()
        } catch (e) {
          if (write === unsaved.current) {
            setSaveError(String(e))
            return
          }
        }
      }
    } finally {
      writingReview.current = false
    }
  }
  function selectID(i: number, id: string) {
    if (pendingPaste.current?.index === i) revision.current++
    const updated = choices.slice(), nextMarks = marks.slice()
    updated[i] = id
    if (marks.length) nextMarks[i] = id ? '' : 'skip'
    saveReview(updated, nextMarks, duplicates)
  }
  function applyBulk(positions: number[] | null) {
    const updated = choices.slice()
    const nextMarks = marks.map((mark, i): ReviewMark => {
      if (!undoable(mark)) return mark
      if (positions) return 'bulk'
      updated[i] = ''
      return mark === 'lastLegacy' ? 'legacy' : ''
    })
    for (const i of positions || []) {
      updated[i] = results[i].candidates![0].track.id
      nextMarks[i] = marks[i] === 'legacy' ? 'lastLegacy' : 'last'
    }
    run(tr('Сохраняем'), async () => {
      await api.SaveReview(updated, duplicates, nextMarks, reviewID)
      choose(updated)
      setMarks(nextMarks)
      setEdit(-1)
      paginate(0)
    })
  }
  async function paste(i: number) {
    if (pendingPaste.current) return
    const snapshot = { index: i, choices, marks, duplicates, detached: false }
    pendingPaste.current = snapshot
    setPasting(true)
    const token = ++revision.current
    try {
      const c = await api.PasteTrack(i, address, reviewID)
      if (token !== revision.current) return
      const rows = results.map((r, n) =>
        n !== i || r.candidates?.some((v) => v.track.id === c.track.id)
          ? r
          : { ...r, candidates: [...(r.candidates || []), c] },
      )
      if (state) setState({ ...state, Rows: rows })
      const updated = snapshot.choices.slice(), nextMarks = snapshot.marks.slice()
      updated[i] = c.track.id
      if (nextMarks.length) nextMarks[i] = ''
      saveReview(updated, nextMarks, snapshot.duplicates)
      if (!snapshot.detached) finishChoice(i)
    } catch (e) {
      if (token === revision.current) {
        if (snapshot.detached) warn(String(e))
        else setLinkError(String(e))
      }
    } finally {
      pendingPaste.current = null
      setPasting(false)
    }
  }
  const exportFree = (mode: 'source' | 'results' | 'file') =>
    run(tr('Готовим отчёт для браузера'), async () => {
      setExportPath('')
      setExportPath(
        await api.ExportFree(mode, mode === 'source' ? selected() : [], mode === 'results' ? choices : []),
      )
    })
  function start() {
    if (!account) {
      connect()
      return
    }
    setStats(initialSearch)
    setSpotifyWait(null)
    run(
      searching,
      async signal => {
        const saved = reviewing ? state?.saved : undefined
        const searchSettings = saved?.Source
          ? { ...s, Mode: saved.Mode, Manual: saved.Manual, Catalogs: saved.Catalogs } : s
        if (changed) {
          await api.SaveSettings(s)
          setSavedValues(s)
        }
        if (signal.aborted) throw 'context canceled'
        const resume = reviewing && (state?.JobID || (saved?.Resume && saved.ID)) || ''
        const result = await api.Search(selected(), searchSettings, resume)
        choose(result.Choices || [])
        setMarks(result.Marks?.length ? result.Marks : (result.Rows || []).map(r => r.status === 'skipped' ? 'skip' : ''))
        if (!resume) setDuplicates(!!s.KeepDuplicates)
        setState({ ...result, saved: saved?.Source ? {
          ...saved, ID: result.JobID || saved.ID, Resume: true,
        } : undefined })
        next(2)
        if (result.Paused || result.BudgetReached) {
          const counts = { ...initialSearch, Calls: result.Calls, Hits: result.Hits }
          for (const r of result.Rows || []) {
            if (r.pending) { counts.Pending++; continue }
            if (r.status === 'auto') counts.Auto++
            else if (r.candidates?.length) counts.Review++
            else counts.Missing++
          }
          setStats(counts)
          confirm('paused')
        }
      },
      selectedCount,
    )
  }
  function navigation(n: number) {
    if (window.innerWidth <= 880) collapse(true)
    if (n === 2)
      run(tr('Открываем историю'), async () => {
        setLocal((await api.LocalHistory()) || [])
        go(2)
      })
    else go(n)
  }
  function openLocal(id: string) {
    run(tr('Открываем сохранённые треки'), () => restoreLocal(id))
  }
  async function restoreLocal(id: string) {
    const { Rows, Choices, Marks, Duplicates, ...saved } = await api.OpenLocal(id)
    const complete = Rows?.filter(r => !r.pending).length || 0
    const partial = saved.Source && complete < saved.Source.length
    clearResults()
    setState({
      Rows, saved, Complete: complete, Calls: 0, Hits: 0, offline: true,
      Notice: partial ? tr('Поиск не завершён.') : '',
    })
    choose(Choices || [])
    setMarks(Marks?.length ? Marks : Rows?.map(r => r.status === 'skipped' ? 'skip' : '') || [])
    setDuplicates(Duplicates)
    next(2)
  }
  function selection(ids: Set<number>, undo = false) {
    if (unsaved.current) {
      run(tr('Сохраняем'), async () => selection(ids, undo))
      return
    }
    revision.current++
    setPreviousPick(undo ? null : picked)
    pick(ids)
    const sequence = ++pickSequence.current
    const save = source.length > 1000 && ids.size > source.length/2
      ? api.SaveExclusions(libraryID.current, sequence, source.filter(t => !ids.has(t.order)).map(t => t.order))
      : api.SaveSelection(libraryID.current, sequence, [...ids])
    save.catch(e => warn(tr('Не удалось сохранить выделение: {0}', message(String(e)))))
    setState(null)
    setMarks([])
    finish(null)
    choose([])
    setStep(1)
  }
  const checking = reviewing
  const showingList = page === 1 || (page === 0 && (step === 1 || checking) && !summary)
  const inLibrary = showingList && !checking
  const suggestFree = !account && !s.ClientID && !restoring
  const unavailableCount = useMemo(() => source.filter(unavailable).length, [source])
  const minutes = useMemo(() => Math.floor(source.reduce((sum, t) =>
    sum + (t.durationMs > 0 ? t.durationMs : 0), 0) / 60000), [source])
  useEffect(() => {
    if ((!showingList && page !== 2) || busy || dialog) return
    const focusSearch = (event: KeyboardEvent) => {
      if (event.ctrlKey && event.code === 'KeyF' && listSearch.current) {
        event.preventDefault()
        listSearch.current.focus()
        listSearch.current.select()
      }
    }
    window.addEventListener('keydown', focusSearch)
    return () => window.removeEventListener('keydown', focusSearch)
  }, [showingList, page, busy, dialog])
  const sortedLibrary = useMemo(() => {
    if (!inLibrary) return []
    const rows = source.map((t,i) => ({t,i}))
    if (sort !== 'order') rows.sort(({t:a},{t:b}) => {
      if (sort === 'duration') return (a.durationMs || Infinity) - (b.durationMs || Infinity)
      const key = sort === 'artist' || sort === 'album' ? sort : 'title'
      return collator.compare(a[key],b[key])
    })
    return rows
  },[source,sort,languageChoice,inLibrary])
  const scopePick = scope === 'selected' || scope === 'excluded' ? picked : null
  const matchingRows = useMemo(() => {
    if (!showingList) return []
    const needle = query.trim().toLowerCase()
    const matches = (t: Source) => !needle || [t.artist, t.title, t.album].join(' ').toLowerCase().includes(needle)
    const filtered = checking
      ? results
          .map((r, i) => ({ t: r.source, i }))
          .filter(({ t, i }) => matches(t) && (provider === 'all' ||
            results[i].candidates?.some(c => c.origin === provider)))
      : sortedLibrary.filter(({ t }) =>
          matches(t) && (scope === 'all' || (scope === 'unavailable'
            ? unavailable(t) : scopePick?.has(t.order) === (scope === 'selected'))))
    return filtered
  }, [showingList, checking, state?.Rows, sortedLibrary, query, scope, scopePick, provider])
  const guided = reviewFilter === 'todo'
  const visible = useMemo(() => !checking || reviewFilter === 'all' ? matchingRows :
    matchingRows.filter(({i}) => {
      if (guided) return needsChoice[i]
      if (reviewFilter === 'skipped') return categories[i] === 'undecided' && marks[i] === 'skip'
      if (reviewFilter === 'found') return categories[i] === 'chosen' || categories[i] === 'undecided'
      if (reviewFilter === 'review') return !results[i].pending && results[i].status !== 'auto'
      return categories[i] === reviewFilter
    }), [checking, matchingRows, reviewFilter, categories, state?.Rows, guided, needsChoice, marks])
  const scopeCounts = useMemo(() => {
    const counts = { chosen: 0, missing: 0, pending: 0, undecided: 0 }
    if (checking) for (const {i} of matchingRows) counts[categories[i]]++
    return counts
  }, [checking, matchingRows, categories])
  const scopedCount = (kind: keyof typeof scopeCounts) => scopeCounts[kind]
  const outsideFilter = checking ? accepted.length - (visible === matchingRows ? scopeCounts.chosen :
    visible.filter(({i}) => choices[i]).length) : 0
  const startAt = Math.min(offset, Math.max(0, Math.floor((visible.length - 1) / 40) * 40))
  const pageRows = checking ? visible.slice(startAt, startAt + 40) : []
  function reviewGroup(group: string) {
    revision.current++
    resetList()
    setReviewFilter(group)
    setAddress('')
    setLinkError('')
    if (group === 'todo') setEdit(needsChoice.indexOf(true))
    if (scroll.current) scroll.current.scrollTop = 0
  }
  function finishChoice(i: number) {
    if (pendingPaste.current && pendingPaste.current.index !== i) pendingPaste.current.detached = true
    setAddress('')
    setLinkError('')
    setEdit(-1)
    if (!guided) return
    // The current row leaves the queue on either selection or explicit skip.
    const pos = visible.findIndex(row => row.i === i)
    if (pos < 0 || visible.length === 1) {
      if (scroll.current) scroll.current.scrollTop = 0
      return
    }
    const next = (pos + 1) % visible.length
    setEdit(visible[next].i)
    paginate(Math.floor((next > pos ? next - 1 : next) / 40) * 40)
  }
  function changePage(start:number,history=false) {
    if (history) {setDeleting(''); setHistoryOffset(start)}
    else {revision.current++; setEdit(-1); paginate(start)}
    if (scroll.current) scroll.current.scrollTop = 0
  }
  const historyPager = historyCount > historySize && <div className="row historyPager">
    <button aria-label={tr('Назад по списку')} disabled={!historyStart} onClick={() => changePage(historyStart-historySize,true)}>←</button>
    <small>{number(historyStart+1)}–{number(Math.min(historyStart+historySize,historyCount))} {tr('из')} {number(historyCount)}</small>
    <button aria-label={tr('Вперёд по списку')} disabled={historyStart+historySize>=historyCount} onClick={() => changePage(historyStart+historySize,true)}>→</button>
  </div>
  const [covers, setCovers] = useState<Record<string, string>>({})
  useCoverLookup(pageRows, covers, setCovers)
  const all = visible.length > 0 && visible.every(({ t }) => picked.has(t.order))
  const compact = () => {
    if (window.innerWidth > 880) localStorage.sidebar = !collapsed ? 'hidden' : 'open'
    collapse(!collapsed)
  }
  const buttonConnect = (
    <button className="soft" disabled={restoring} onClick={connect}>
      <Plus />
      {tr('Подключить')}
    </button>
  )
  const chooseList = (
    <div className={checking ? 'listbox reviewList' : 'listbox'}>
      <div className={checking ? 'reviewControls' : 'libraryControls'}>
      <div className="searchbar">
        <Search />
        <input
          placeholder={tr('Трек, исполнитель или альбом')}
          ref={listSearch}
          aria-label={tr('Поиск по списку')}
          title={tr('Трек, исполнитель или альбом · Ctrl+F')}
          onKeyDown={e => { if (e.key === 'Escape') { filter(''); paginate(0) } }}
          value={query}
          onChange={(e) => {
            if (checking) {revision.current++; setEdit(-1)}
            filter(e.target.value)
            paginate(0)
          }}
        />
        {query && (
          <button aria-label={tr('Сбросить поиск')} onClick={() => { revision.current++; setEdit(-1); filter(''); paginate(0) }}>
            <X />
          </button>
        )}
        {checking && (listenHits + chartHits + pastedHits > 0) && (
          <select aria-label={tr('Источник вариантов')} value={provider}
            onChange={e => {revision.current++; setProvider(e.target.value); setReviewFilter('all'); setEdit(-1); paginate(0)}}>
            <option value="all">{tr('Все источники')}</option>
            {!!listenHits && <option value="ListenBrainz">ListenBrainz · {number(listenHits)}</option>}
            {!!chartHits && <option value="Kworb">Kworb · {number(chartHits)}</option>}
            {!!pastedHits && <option value="pasted">{tr('Вручную ·')} {number(pastedHits)}</option>}
          </select>
        )}
        {!checking && (
          <div className="libraryFilters">
            <select aria-label={tr('Показать треки')} value={scope}
              onChange={(e) => { setScope(e.target.value); paginate(0) }}>
              <option value="all">{tr('Все треки')}</option>
              <option value="selected">{tr('Выбранные')}</option>
              <option value="excluded">{tr('Не выбраны')}</option>
              <option value="unavailable">{tr('Недоступные')}</option>
            </select>
            <select aria-label={tr('Сортировка')} title={tr('При переносе сохранится исходный порядок')}
              value={sort} onChange={(e) => { setSort(e.target.value); paginate(0) }}>
              <option value="order">{tr('Как в Яндексе')}</option>
              <option value="title">{tr('По названию')}</option>
              <option value="artist">{tr('По исполнителю')}</option>
              <option value="album">{tr('По альбому')}</option>
              <option value="duration">{tr('По длительности')}</option>
            </select>
          </div>
        )}
      </div>
      <div className="row tools">
        {checking ? (
          <select aria-label={tr('Варианты переноса')} value={reviewFilter}
            onChange={e => {revision.current++;setReviewFilter(e.target.value);setEdit(-1);paginate(0)}}>
            <option value="all">{tr('Все статусы ·')} {number(matchingRows.length)}</option>
            <option value="todo">{tr('Нужно выбрать')}</option>
            <option value="skipped">{tr('Пропущено вручную')}</option>
            <option value="found">{tr('С вариантами ·')} {number(scopedCount('chosen') + scopedCount('undecided'))}</option>
            <option value="undecided">{tr('Вариант не выбран ·')} {number(scopedCount('undecided'))}</option>
            {provider === 'all' && <option value="missing">{tr('Без вариантов ·')} {number(scopedCount('missing'))}</option>}
            <option value="chosen">{tr('Выбрано ·')} {number(scopedCount('chosen'))}</option>
            {!freeResults && <option value="review">{tr('Только спорные')}</option>}
            {categories.includes('pending') && <option value="pending">{tr('Поиск не завершён')}</option>}
          </select>
        ) : (
          <label>
            <input
              type="checkbox"
              checked={all}
              disabled={!visible.length}
              ref={(el) => {
                if (el) el.indeterminate = !all && visible.some(({ t }) => picked.has(t.order))
              }}
              onChange={() => {
                const ids = new Set(picked)
                visible.forEach(({ t }) => (all ? ids.delete(t.order) : ids.add(t.order)))
                selection(ids)
              }}
            />
            {all ? tr('Снять выделение') : tr('Выбрать все')}{query || scope !== 'all' ? ` · ${number(visible.length)}` : ''}
          </label>
        )}
        {!checking ? <>
          {previousPick && <button className="undoPick" title={tr('Отменить последнее изменение выделения')}
            aria-label={tr('Отменить последнее изменение выделения')} onClick={() => selection(previousPick, true)}><RotateCcw /></button>}
          <small role="status" title={tr('Выбор во всей коллекции, включая скрытые фильтром треки')}>
            {tr('Выбрано')} <b>{number(picked.size)}</b> {tr('из')} {number(source.length)}
          </small>
        </> : <>
        <small>
          {visible.length ? startAt + 1 : 0}–{Math.min(visible.length, startAt + 40)} {tr('из')}{' '}
          {number(visible.length)}
        </small>
        <button aria-label={tr('Назад по списку')} disabled={!startAt} onClick={() => changePage(startAt - 40)}>
          <ChevronLeft />
        </button>
        <button
          aria-label={tr('Вперёд по списку')}
          disabled={startAt + 40 >= visible.length}
          onClick={() => changePage(startAt + 40)}
        >
          <ChevronRight />
        </button>
        </>}
      </div>
      </div>
      {!visible.length && <div className="empty" role="status">
        <p>{guided && !toReview ? tr('Все варианты проверены') : tr('Нет подходящих записей')}</p>
        <button className="soft" onClick={resetList}>{guided && !toReview ? tr('Показать все треки') : tr('Сбросить фильтры')}</button>
      </div>}
      {!checking && !!visible.length && <LibraryWindow key={JSON.stringify([query, sort, scope])}
        rows={visible} picked={picked} selection={selection} covers={covers} merge={setCovers} />}
      {pageRows.map(({ t, i }) => {
        const r = results[i],
          candidate = r.candidates?.find((c) => c.track.id === choices[i]),
          previewLink = candidate || (freeResults ? r.candidates?.[0] : undefined),
          linksOnly = !r.pending && !!r.candidates?.length && r.candidates.every(c => c.origin === 'ListenBrainz')
        const toggleComparison = () => {
          if (pendingPaste.current) {
            if (pendingPaste.current.index === i) revision.current++
            else pendingPaste.current.detached = true
          }
          setAddress('')
          setLinkError('')
          setEdit(edit === i ? -1 : i)
        }
        return (
          <div key={i} className="result" onKeyDown={event => {
            if (event.key === 'Escape' && edit === i) {
              revision.current++
              setEdit(-1)
              event.currentTarget.querySelector<HTMLButtonElement>('.track button[aria-expanded="true"]')?.focus()
            }
          }}>
            <div className="row track">
              <TrackInfo t={t} covers={covers} />
              <small>{duration(t.durationMs)}</small>
              <ArrowRight />
              {linksOnly ? <div className="linkChoices">
                {r.candidates!.length === 1 ? <>
                  <button className="openLink" onClick={() => api.OpenTrack(r.candidates![0].track.id)}>
                    <ExternalLink />{tr('Открыть в Spotify')}
                  </button>
                  <button className="soft" aria-pressed={!!candidate}
                    onClick={() => {selectID(i, candidate ? '' : r.candidates![0].track.id); finishChoice(i)}}>
                    {candidate ? tr('Снять выбор') : tr('Выбрать')}
                  </button>
                </> : <button className="soft" aria-expanded={edit === i} onClick={toggleComparison}>
                  {candidate ? tr('Выбрана ссылка {0} из {1}', r.candidates!.indexOf(candidate) + 1, r.candidates!.length) :
                    tr('Проверить ссылки ({0})', r.candidates!.length)}
                </button>}
              </div> : <>
              <button className="versionPicker"
                aria-label={tr('Версия Spotify: ') + t.title + (candidate?.track.name ? ` · ${candidate.track.name}` : '')}
                title={tr('Сравнить и изменить')}
                aria-expanded={edit === i}
                disabled={r.pending}
                onClick={toggleComparison}
              >
                {r.pending ? tr('Ожидает уточнения') : !r.candidates?.length ? tr('Найти вручную') :
                  candidate ? <VersionInfo candidate={candidate} index={r.candidates.indexOf(candidate)} /> :
                  tr('Выбрать версию ({0})', r.candidates.length)}
                {!r.pending && <ChevronDown />}
              </button>
              <button
                title={tr('Открыть в Spotify')}
                disabled={!previewLink}
                onClick={() => previewLink && api.OpenTrack(previewLink.track.id)}
              >
                <ExternalLink />
              </button>
              </>}
              {linksOnly && r.candidates!.length === 1 && <button
                disabled={r.pending}
                title={tr('Сравнить и изменить')}
                aria-label={tr('Проверить: ') + t.title}
                aria-expanded={edit === i}
                onClick={toggleComparison}
              >
                <ChevronDown />
              </button>}
            </div>
            {edit === i && (
              <div className="compare">
                <Comparison key={choices[i]} result={r} chosen={choices[i]} remaining={guided ? visible.length : 0}
                  exitQueue={() => reviewGroup('all')}
                  decide={(id) => {
                    if (!id || id !== choices[i]) selectID(i, id)
                    finishChoice(i)
                  }} />
                <div className="row">
                  <button onClick={() => api.OpenSearch(i, false)}>Spotify ↗</button>
                  <button onClick={() => api.OpenSearch(i, true)}>Google ↗</button>
                </div>
                <form
                  className="field"
                  onSubmit={(e) => {
                    e.preventDefault()
                    paste(i)
                  }}
                >
                  <input
                    aria-label={tr('Ссылка на запись')}
                    value={address}
                    onChange={(e) => {
                      revision.current++
                      setAddress(e.target.value)
                      setLinkError('')
                    }}
                    placeholder={tr('Ссылка Spotify или spotify:track:…')}
                  />
                  <button disabled={pasting || !address.trim()} className="soft">
                    {tr('Выбрать')}
                  </button>
                </form>
                {linkError && <small role="alert">{message(linkError)}</small>}
              </div>
            )}
            {edit !== i && !!r.candidates?.length && !r.pending && (
              <div className="choiceStatus">
                {candidate ? <span><Check />{undoable(marks[i]) || marks[i] === 'bulk' ? tr('Массовый выбор') :
                  r.status === 'auto' && candidate === r.candidates[0] ? tr('Автовыбор') : tr('Выбрано')}</span> :
                  marks[i] === 'skip' ? tr('Пропущено вручную') : tr('Не выбрано')}
                {candidate?.origin === 'pasted' ? tr(' · Ссылка вручную, доступность не проверена') :
                  ['Kworb', 'ListenBrainz'].includes((candidate || r.candidates[0]).origin || '') &&
                  ` · ${(candidate || r.candidates[0]).origin}${candidate ? '' : ' · ' + tr('Проверить в Spotify')}`}
              </div>
            )}
            {!!r.unavailable?.length && <small>{tr('Есть недоступные издания Spotify')}</small>}
            {edit !== i && !candidate && !r.pending && marks[i] !== 'skip' && !r.candidates?.length &&
              <small>{message(r.note) || tr('Нет вариантов')}</small>}
          </div>
        )
      })}
    </div>
  )
  return (
    <div className={'shell ' + (collapsed ? 'compact' : '')}>
      <WindowBar blocked={!!busy || !!dialog} close={() => {
        if (unsaved.current) run(tr('Сохраняем'), async () => window.runtime.Quit())
        else window.runtime.Quit()
      }} />
      <aside inert={!!busy || !!dialog}>
        <div className="brand">
          <img className="symbol" alt="" draggable={false} src="/tuneport.png" />
          <b>TunePort</b>
        </div>
        <nav>
          {sections.map((title, i) => {
            const Icon = icons[i]
            return (
              <button
                title={title}
                key={title}
                className={page === i ? 'active' : ''}
                onClick={() => navigation(i)}
              >
                <Icon />
                <span>{title}</span>
              </button>
            )
          })}
        </nav>
        <div className="sideEnd">
          <button title={collapsed ? tr('Развернуть') : tr('Свернуть')} onClick={compact}>
            {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
            <span>{tr('Свернуть панель')}</span>
          </button>
        </div>
      </aside>
      <main inert={!!busy || !!dialog}>
        <div ref={scroll} className="scroll" key={page === 1 ? 'library' : page + '-' + step + '-' + summary}>
          <div className={'body ' + (page === 0 && step === 0 && !finished ? 'home' : '')}>
            <header>
              {page === 0 && !summary && (
                <div className="steps">
                  {steps.map((text, i) => (
                    <button
                      key={text}
                      disabled={(i === 1 && !source.length) || (i === 2 && !state)}
                      onClick={() => next(i)}
                      aria-current={i === step ? 'step' : undefined}
                    >
                      {i > 0 && <ChevronRight />}
                      {text}
                    </button>
                  ))}
                </div>
              )}
              {page === 0 && step === 0 && !summary ? (
                <button className="account" onClick={() => confirm('guide')}>
                  <CircleHelp />{tr('Как перенести музыку?')}
                </button>
              ) : <button className="account" disabled={restoring} onClick={() => (account ? go(3) : connect())}>
                {restoring ? <LoaderCircle className="spin" /> : <UserRound />}
                {restoring ? tr('Проверяем вход…') : account ? <span title={account}>{account}</span> : tr('Войти в Spotify')}
                {account && <ChevronDown />}
              </button>}
            </header>
            {restoreError && !account && (
              <div className="alert loginIssue">
                <span>{tr('Не удалось восстановить вход в Spotify.')} {message(restoreError)}</span>
                <button onClick={() => run(tr('Проверяем вход в Spotify'), restoreSession)}>{tr('Повторить')}</button>
                <button aria-label={tr('Скрыть сообщение')} onClick={() => setRestoreError('')}><X /></button>
              </div>
            )}
            {saveError && <div role="alert" className="alert operationError">
              <CircleAlert />{tr('Правки не сохранены.')} {message(saveError)}
              <button onClick={() => run(tr('Сохраняем'), async () => {})}>{tr('Повторить сохранение')}</button>
            </div>}
            {error && !saveError && (
              <div role="alert" className="alert operationError">
                <CircleAlert />
                {message(error)}
                <button aria-label={tr('Скрыть ошибку')} onClick={() => warn('')}>
                  <X />
                </button>
              </div>
            )}
            {exportPath && (
              <div role="status" className="alert savedFile">
                <Check />
                <span>{tr('Список сохранён:')} {exportPath}</span>
                <button aria-label={tr('Скрыть уведомление')} onClick={() => setExportPath('')}>
                  <X />
                </button>
              </div>
            )}
            {checking && !summary && !!results.length && <button className="soft libraryExport"
              onClick={() => confirm('exportReview')}><Download />{tr('Экспорт')}</button>}
            {inLibrary && !!source.length && <button className="soft libraryExport" disabled={!picked.size}
              title={tr('Сохранить выбранные треки')} onClick={() => confirm('exportSelection')}>
              <Download />{tr('Экспорт')}
            </button>}
            {page === 3 && <label className="languageControl">
              {language === 'ru' ? 'Язык' : 'Language'}
              <select value={languageChoice} onChange={event => {
                const choice = event.target.value as Language
                changeLanguage(choice)
                setLanguageChoice(choice)
              }}>
                <option value="system">{language === 'ru' ? 'Системный' : 'System default'}</option>
                <option value="ru" lang="ru">Русский</option>
                <option value="en" lang="en">English</option>
              </select>
            </label>}
            <h1>
              {page
                ? sections[page]
                : finished
                  ? tr('Итоги добавления в Spotify')
                  : copied
                    ? tr('Ссылки скопированы')
                    : checking && !results.length && state?.Notice ? tr('Поиск треков')
                    : [tr('Перенос музыки'), tr('Выберите треки'), tr('Проверьте совпадения')][step]}
            </h1>
            {page === 0 && !step && !summary && (
              <>
                <div className="homeHint" role="status">
                  {loadingCollection ? tr('Проверяем сохранённую коллекцию…') : source.length ?
                    tr('Коллекция готова. Выберите треки для переноса или загрузите другую коллекцию.') :
                    tr('Начните с открытого плейлиста или архива «Мне нравится». Затем выберите треки, проверьте версии и скопируйте ссылки в Spotify.')}
                </div>
                <Route count={source.length} account={account} connect={connect} restoring={restoring} />
                <div className="tabs">
                  <button aria-pressed={tab === 'link'} onClick={() => setTab('link')}>
                    <Link2 />
                    {tr('Ссылка на плейлист')}
                  </button>
                  <button aria-pressed={tab === 'archive'} onClick={() => setTab('archive')}>
                    <Archive />{tr('Мне нравится')}
                  </button>
                  <button aria-pressed={tab === 'file'} onClick={() => setTab('file')}>
                    <FileJson />
                    {tr('Файл JSON')}
                  </button>
                </div>
                {tab === 'link' ? (
                  <form className={source.length ? '' : 'firstImport'}
                    onSubmit={(e) => {
                      e.preventDefault()
                        if (!loadingCollection && link.trim()) load(link.trim())
                    }}
                  >
                    <div className="importLine">
                      <div className="field">
                        <input
                          aria-label={tr('Ссылка на плейлист')}
                          placeholder="https://music.yandex.ru/playlists/…"
                          value={link}
                          onChange={(e) => setLink(e.target.value)}
                        />
                        <button
                          type="button"
                          title={link ? tr('Очистить ссылку') : tr('Вставить из буфера обмена')}
                          onClick={async () => {
                            if (link) {
                              setLink('')
                              return
                            }
                            try {
                              setLink((await window.runtime.ClipboardGetText()).trim())
                            } catch {
                              warn(tr('Вставьте ссылку с помощью Ctrl+V'))
                            }
                          }}
                        >
                          {link ? <X /> : <Clipboard />}
                        </button>
                      </div>
                      <button className="soft" disabled={loadingCollection || !link.trim()}>
                        {tr('Загрузить')}
                      </button>
                    </div>
                    {!source.length && <small>{tr('В открытом плейлисте Яндекс Музыки нажмите «Поделиться» → «Скопировать ссылку».')}</small>}
                  </form>
                ) : tab === 'archive' ? (
                  <form key="archive" className="archiveImport" onSubmit={e => {
                    e.preventDefault()
                    const input = e.currentTarget.elements.namedItem('archivePassword') as HTMLInputElement
                    const password = input.value
                    input.value = ''
                    if (!loadingCollection && password) load('', password)
                  }}>
                    <p className="archiveHint">{tr('Запросите архив данных «Музыки» в')} <button type="button" className="dashboardLink"
                      onClick={() => window.runtime.BrowserOpenURL('https://yandex.ru/support/id/ru/data')}>{tr('Яндекс ID')} <ExternalLink /></button>{tr('. Введите пароль архива и выберите файл .zip или .7z.')}</p>
                    <div className="importLine">
                      <div className="field">
                        <input type="password" name="archivePassword" required autoComplete="off"
                          placeholder={tr('Пароль архива Яндекс ID')} aria-label={tr('Пароль архива Яндекс ID')} />
                      </div>
                      <button className="soft" disabled={loadingCollection}>{tr('Выбрать архив')}</button>
                    </div>
                    <label><input type="checkbox" checked={archiveRepeats}
                      onChange={e => setArchiveRepeats(e.target.checked)} />{tr('Сохранить повторные добавления')}</label>
                    <small>{tr('Сначала новые треки. Нужен интернет. Пароль не сохраняется.')}</small>
                  </form>
                ) : (
                  <button className="file" disabled={loadingCollection} onClick={() => load('')}>
                    <FileJson />
                    {tr('Выбрать коллекцию TunePort (.json)')}
                  </button>
                )}
                {!!source.length && <small className="replaceHint">{tr('Успешный импорт заменит текущую коллекцию.')}</small>}
                {(!!source.length || !!account || !!s.ClientID) && <div className="advanced">
                  <button aria-expanded={advanced} onClick={() => toggle(!advanced)}>
                    <SlidersHorizontal />
                    {tr('Настройки поиска')}<small>{searchModes().find((m) => m[0] === s.Mode)?.[1]}</small>
                    <ChevronDown style={{ transform: advanced ? 'rotate(180deg)' : '' }} />
                  </button>
                  {advanced && <Options s={s} update={update} />}
                </div>}
                <footer className={source.length ? 'continueImport' : ''}>
                  <button
                    title={tr('Продолжить проверку из файла TunePort (.jsonl) без входа в Spotify')}
                    onClick={() => review(true)}
                  >
                    <FolderOpen />
                    {tr('Открыть черновик')}
                  </button>
                  {!!source.length && <button className="primary" onClick={() => next(1)}>
                    {tr('Выбрать треки')}
                    <ArrowRight />
                  </button>}
                </footer>
              </>
            )}
            {(page === 1 || (page === 0 && step === 1 && !finished)) && (
              <>
                {loadingCollection ? <p>{tr('Восстанавливаем коллекцию…')}</p> : !source.length ? (
                  <div className="empty">
                    <Library />
                    <h2>{tr('Коллекция пока пуста')}</h2>
                    <p>{tr('Загрузите плейлист, архив «Мне нравится» или сохранённый JSON.')}</p>
                    <button className="primary" onClick={() => next(0)}>
                      {tr('Загрузить коллекцию')}
                    </button>
                  </div>
                ) : (
                  <>
                    {recovered && <small>{tr('Восстановлено из истории поиска. Для обновления сведений загрузите плейлист заново.')}</small>}
                    <div className="libraryMeta">
                      <span>{tr('Треков:')} {number(source.length)}</span>
                      {minutes > 0 && <span title={tr('Общая длительность треков с известным временем')}>
                        {minutes >= 60 && tr('{0} ч ', number(Math.floor(minutes / 60)))}{minutes % 60} {tr('мин')}
                      </span>}
                      {!!unavailableCount && <button aria-pressed={scope === 'unavailable'}
                        title={tr('Показать недоступные в Яндексе треки. Их всё ещё можно искать в Spotify.')}
                        onClick={() => {filter(''); setScope(scope === 'unavailable' ? 'all' : 'unavailable')}}>
                        {tr('Недоступны в Яндексе:')} {number(unavailableCount)}
                      </button>}
                      {account && !!picked.size && <span className="queryEstimate"
                        title={tr('Основные запросы без учёта кэша. Загрузка альбомов и уточнения тоже расходуют лимит.')}>
                        {tr('Запросов: до')} {number(primaryQueries)} {tr('· Лимит:')} {number(s.Budget)}
                      </span>}
                      {!account && !restoring && <span className="searchHint">{tr('«Без входа» найдёт часть ссылок без настройки. Для поиска по всему каталогу подключите Spotify.')}</span>}
                    </div>
                    {chooseList}
                    <footer className="libraryActions">
                      <button onClick={() => next(0)}>
                        <ChevronLeft />{tr('К импорту')}
                      </button>
                      <button className={suggestFree ? 'primary' : 'soft'} disabled={!picked.size} onClick={() => confirm('free')}>
                        {tr('Без входа')}
                      </button>
                      <button className={suggestFree ? 'soft' : 'primary'} disabled={!picked.size || restoring} onClick={account ? start : connect}>
                        {restoring ? tr('Проверяем вход…') : account ? tr('Найти в Spotify') : tr('Подключить Spotify')}
                        <ArrowRight />
                      </button>
                    </footer>
                  </>
                )}
              </>
            )}
            {checking && !summary && state && (
              <>
                {state.Notice && (
                  <div className="resumeNotice">
                    {!!quotaUntil && (
                      <p className="outstanding">{tr('Spotify ограничил поиск до')} {new Date(quotaUntil).toLocaleString(locale)}{tr('. Повторный вход не ускорит снятие ограничения.')}</p>
                    )}
                    {restoring ? <p>{tr('Проверяем вход в Spotify…')}</p> : needsLogin ? account ? (
                      <>
                        <p>{tr('Подключён Spotify:')} {account}{tr('. У этой записи другой аккаунт, Client ID или регион. Можно начать отдельный поиск по тем же трекам.')}</p>
                        <div className="row">
                          <button className="soft" onClick={connect}>{tr('Сменить аккаунт')}</button>
                          <button className="primary" onClick={start}>{tr('Новый поиск для')} {account}</button>
                        </div>
                      </>
                    ) : (
                      <>
                        <p>{tr('Список треков сохранён. Войдите в Spotify, чтобы продолжить поиск.')}</p>
                        <button className="primary" onClick={connect}>{tr('Войти в Spotify')}<ArrowRight /></button>
                      </>
                    ) : (
                      <>
                        <p>{state.offline ? tr('Spotify подключён: {0}. Сохранённый список открыт.', account) : message(state.Notice)}</p>
                        <button className="primary" disabled={!!quotaUntil && (!s.Wait || !state.offline)} onClick={start}>{quotaUntil && s.Wait && state.offline ? tr('Продолжить с ожиданием') : tr('Продолжить')}<ArrowRight /></button>
                      </>
                    )}
                  </div>
                )}
                {!!results.length && <>
                <div className="reviewStats" role="group" aria-label={tr('Итоги поиска')}>
                  <button aria-pressed={reviewFilter === 'all'} onClick={() => reviewGroup('all')}>{tr('Все треки')} <b>{number(results.length)}</b></button>
                  <button aria-pressed={reviewFilter === 'chosen'} onClick={() => reviewGroup('chosen')}>{tr('Выбрано')} <b>{number(accepted.length)}</b></button>
                  {!!toReview && <button className="queueStart" aria-pressed={guided} onClick={() => reviewGroup('todo')}>
                    {tr('Проверить по очереди')} <b>{number(toReview)}</b><ArrowRight />
                  </button>}
                  {undecided > toReview && <button aria-pressed={reviewFilter === 'skipped'} onClick={() => reviewGroup('skipped')}>
                    {tr('Пропущено вручную')} <b>{number(undecided - toReview)}</b></button>}
                  {!!missing && <button aria-pressed={reviewFilter === 'missing'} onClick={() => reviewGroup('missing')}>
                    {tr('Без вариантов')} <b>{number(missing)}</b></button>}
                  {pending > 0 && <button aria-pressed={reviewFilter === 'pending'} onClick={() => reviewGroup('pending')}>
                    {tr('Поиск не завершён')} <b>{number(pending)}</b></button>}
                </div>
                <small className="reviewHint">
                  {reviewFilter === 'missing' || (!toReview && !chosen && missing) ?
                    tr('Откройте «Найти вручную» и вставьте ссылку на трек из Spotify.') :
                    !toReview ? (chosen ? tr('Выбранные треки готовы к переносу. Нажмите «Скопировать ссылки» и вставьте их в плейлист Spotify.') :
                      tr('Выберите записи для переноса.')) :
                    freeResults ?
                      tr('Откройте ссылки в Spotify перед выбором. В перенос попадут только выбранные треки.') :
                      chosen ? tr('Проверьте оставшиеся версии по очереди или скопируйте уже выбранные треки.') :
                      tr('Слева — оригинал из Яндекса. Выберите подходящую версию Spotify справа.')}
                </small>
                <div className="reviewActions">
                  {bulkAllowed && !!toReview && <button className="soft" onClick={() => confirm('bulk')}>
                    <Check />{tr('Массовый выбор')}
                  </button>}
                  {!!undoCount && <button className="undoBulk" onClick={() => applyBulk(null)}
                    title={tr('Отменить последний массовый выбор')}>
                    <RotateCcw />{tr('Отменить выбор · {0}', number(undoCount))}
                  </button>}
                {state.offline && !state.saved?.Source && !state.saved?.ID?.startsWith('copy-') && missingCharts > 0 &&
                  <button className="soft" onClick={findMissing} title={tr('Сопоставить пропуски с публичными чартами Kworb. Проверка может занять несколько минут.')}>
                    <Search />{tr('Поискать в Kworb ·')} {number(missingCharts)}
                  </button>}
                  <label>
                    <input
                      type="checkbox"
                      checked={duplicates}
                      onChange={(e) => {
                        setDuplicates(e.target.checked)
                        if (results.length) saveReview(choices, marks, e.target.checked)
                      }}
                    />
                      {tr('Оставить повторы')}{accepted.length > chosen && ` · ${number(accepted.length - chosen)}`}
                  </label>
                <details className="reviewMeta">
                  <summary>{tr('Детали поиска')}</summary>
                  <span>{tr('С вариантами:')} {number(accepted.length + undecided)} {tr('из')} {number(state.Complete + pending)}</span>
                  {!!listenHits && <span>ListenBrainz: {number(listenHits)}</span>}
                  {!!chartHits && <span>Kworb: {number(chartHits)}</span>}
                  {!state.offline && <span>{tr('Запросы:')} {number(state.Calls)} {tr('· Кэш:')} {number(state.Hits)}</span>}
                </details>
                <details className="copyHelp">
                  <summary>{tr('Как вставить в Spotify?')}</summary>
                  <p>
                    {tr('Откройте пустой плейлист в приложении Spotify для Windows. Нажмите вне строки поиска и вставьте ссылки через Ctrl+V. Для добавления в «Любимые» выделите треки через Ctrl+A и откройте контекстное меню.')}
                  </p>
                </details>
                </div>
                {hasPasted && (
                  <small>
                    {tr('Ссылки вручную доступны для копирования и экспорта. Проверьте их перед вставкой.')}
                  </small>
                )}
                {chooseList}
                </>}
                <footer className="exports reviewFooter">
                  {outsideFilter > 0 && <small role="status">{tr('Вне фильтра выбрано:')} {number(outsideFilter)}{tr('. Эти треки тоже войдут в перенос.')}</small>}
                  <button onClick={() => state.saved ? navigation(2) : next(source.length ? 1 : 0)}>
                    <ChevronLeft />
                    {tr('Назад')}
                  </button>
                  {!!results.length && account && !state.offline && !hasPasted && (
                    <button className="soft" disabled={!chosen} onClick={() => confirm('save')}>
                      {tr('В «Любимые» ·')} {number(chosen)}
                    </button>
                  )}
                  {!!results.length && <button className="primary" disabled={!chosen}
                    title={tr('Скопировать выбранные ссылки со всех страниц независимо от фильтров')} onClick={() => output('copy')}>
                    <Copy />
                    {tr('Скопировать ссылки ·')} {number(totalLinks)}
                  </button>}
                </footer>
              </>
            )}
            {summary && state && (
              <section className="outcome">
                <Route phase={finished ? 'done' : 'ready'} />
                <div className="matchStats">
                  <div><strong>{number(finished ? finished.Added?.length || 0 : copied)}</strong>
                    {finished ? tr('Добавлено в Spotify') : tr('Ссылок скопировано')}</div>
                  {finished && <div><strong>{number(finished.Existing)}</strong>{tr('Уже в библиотеке')}</div>}
                  <div><strong>{number(accepted.length - chosen)}</strong>
                    {!finished && duplicates ? tr('Повторных ссылок оставлено') : tr('Повторных ссылок исключено')}</div>
                </div>
                {!finished ? (
                  <>
                    <h2>{tr('Вставьте треки в Spotify')}</h2>
                    <p>{tr('Откройте пустой плейлист в приложении Spotify для Windows. Щёлкните вне строки поиска и нажмите')} <kbd>Ctrl</kbd> + <kbd>V</kbd>{tr('. TunePort не проверяет вставку.')}</p>
                    <small>{tr('Для добавления в «Любимые» выделите треки через Ctrl+A и откройте контекстное меню.')}</small>
                  </>
                ) : (
                  <p>{tr('Аккаунт:')} {account}. {finished.Added?.length ? tr('В истории можно отменить добавление новых треков.') : tr('Все выбранные треки уже были в библиотеке.')}</p>
                )}
                <section className="receiptSelection" aria-label={tr('Итоги выбора')}>
                  <div className="receiptTotal">
                    <strong>{tr('Выбрано')} {number(accepted.length)} {tr('из')} {number(totalPositions)}</strong>
                    <span>{selectionLabel}</span>
                  </div>
                  <progress aria-label={tr('Доля выбранных позиций')} value={accepted.length} max={Math.max(1, totalPositions)} />
                  <small>{tr('Автовыбор:')} {number(autoPicked)} {tr('· Вручную:')} {number(accepted.length - autoPicked - bulkCount)}
                    {!!bulkCount && tr(' · Массовый выбор: {0}', number(bulkCount))}
                    {accepted.length > chosen && tr(' · С учётом повторов')}</small>
                  {!!undecided && <div className="receiptGroup">
                    <div>
                      {!!toReview && <button onClick={() => returnToReview('todo')}>{tr('Проверить по очереди')} · {number(toReview)}<ChevronRight /></button>}
                      {undecided > toReview && <button onClick={() => returnToReview('skipped')}>{tr('Пропущено вручную')} · {number(undecided - toReview)}<ChevronRight /></button>}
                    </div>
                    <button title={tr('Сохранить все треки без выбора, включая пропущенные')} onClick={() => output('undecided')}><Download />{tr('Все без выбора · JSON')}</button>
                  </div>}
                  {!!missing && <div className="receiptGroup">
                    <button onClick={() => returnToReview('missing')} title={tr('Открыть список на экране проверки')}>
                      {tr('Без вариантов')} · {number(missing)}<ChevronRight />
                    </button>
                    <button aria-label={tr('Сохранить JSON: {0}', tr('Без вариантов'))} title={tr('Сохранить для повторного поиска')}
                      onClick={() => output('missing')}><Download />JSON</button>
                  </div>}
                </section>
                {pending > 0 && <p className="outstanding">{tr('Поиск не завершён. Осталось треков:')} {number(pending)}.
                  {!state.offline && tr(' Вернитесь к проверке, чтобы продолжить.')}</p>}
                <div className="row receiptActions">
                  {finished ? (
                    <button className="soft" onClick={() => {setSpotifyHistory(true); setUndoOnly(false); navigation(2)}}><History />{tr('История')}</button>
                  ) : (
                    <button className="soft" onClick={() => output('copy')}>
                      {recopied ? <Check /> : <Copy />}{recopied ? tr('Скопировано ещё раз') : tr('Скопировать ещё раз')}
                    </button>
                  )}
                  <button onClick={() => confirm('exportReview')}><Download />{tr('Экспорт результатов')}</button>
                </div>
                <footer>
                  <button onClick={() => returnToReview()}><ChevronLeft />{tr('К проверке')}</button>
                  <button className="primary" onClick={() => {
                    if (unsaved.current) {
                      run(tr('Сохраняем'), async () => { clearResults(); next(0) })
                      return
                    }
                    clearResults()
                    next(0)
                  }}>{tr('Новый перенос')}<ArrowRight /></button>
                </footer>
              </section>
            )}
            {page === 2 && (
              <section className="localHistory">
                <div className="tabs">
                  <button aria-pressed={!spotifyHistory} onClick={() => setSpotifyHistory(false)}>
                    <Library />{tr('На компьютере ·')} {number(local.length)}
                  </button>
                  <button aria-pressed={spotifyHistory} onClick={() => {setDeleting(''); setSpotifyHistory(true)}}>
                    <Mark spotify />{tr('Изменения в Spotify')}
                  </button>
                </div>
                {!spotifyHistory ? <>
                {!!local.length && <div className="historyFilters searchbar">
                  <Search />
                  <input ref={listSearch} aria-label={tr('Поиск по истории')} title={tr('Первый трек или дата · Ctrl+F')} placeholder={tr('Первый трек или дата')} value={historyQuery}
                    onKeyDown={e => { if (e.key === 'Escape') setHistoryQuery('') }}
                    onChange={e => {setDeleting(''); setHistoryQuery(e.target.value)}} />
                  {historyQuery && <button aria-label={tr('Очистить поиск по истории')} onClick={() => {setHistoryQuery(''); setDeleting('')}}><X /></button>}
                  <select aria-label={tr('Тип записи')} value={historyKind} onChange={e => {setDeleting(''); setHistoryKind(e.target.value)}}>
                    <option value="all">{tr('Все записи')}</option>
                    <option value="partial">{tr('Незавершённые поиски ·')} {local.filter(unfinished).length}</option>
                    <option value="complete">{tr('Завершённые поиски')}</option>
                    <option value="review">{tr('Проверки')}</option>
                    <option value="copy">{tr('Буфер обмена')}</option>
                  </select>
                </div>}
                {!!local.length && <p className="historyInfo" role="status">{tr('Записей:')} {number(localMatches.length)} {tr('· Для просмотра вход в Spotify не нужен.')}</p>}
                {!local.length && <p className="empty">{tr('Здесь появятся поиски, проверки и скопированные списки.')}</p>}
                {!!local.length && !localMatches.length && <div className="empty">
                  <p>{tr('Нет подходящих записей')}</p>
                  <button className="soft" onClick={() => {setHistoryQuery(''); setHistoryKind('all'); setDeleting('')}}>{tr('Сбросить фильтры')}</button>
                </div>}
                {historyPager}
                {localMatches.slice(historyStart,historyStart+historySize).map(item => (
                  <div className="row history" key={item.ID}>
                    {item.Kind === 'job' ? <Search /> : item.Kind === 'copy' ? <Copy /> : <Library />}
                    <div className="name">
                      <strong title={item.Title}>
                        {historyKinds[item.Kind]}
                        {item.Title && ` · ${item.Title}`}
                      </strong>
                      <small>{dateLabels.get(item.ID)} · {item.Kind === 'copy'
                        ? tr('Ссылок: {0}', number(item.Links))
                        : item.Kind === 'review' ? tr('Треков: {0}', number(item.Total))
                        : unfinished(item) ? tr('Готово: {0} из {1}', number(item.Complete), number(item.Total))
                        : tr('Поиск завершён · {0}', number(item.Total))}</small>
                      {unfinished(item) && <progress aria-label={tr('Выполнено')} max={item.Total} value={item.Complete} />}
                      {deleting === item.ID && <small className="outstanding">{tr('Удалится только эта запись и её прогресс. Коллекция и Spotify не изменятся.')}</small>}
                    </div>
                    {deleting === item.ID ? (
                      <>
                        <button onClick={() => setDeleting('')}>{tr('Отмена')}</button>
                        <button className="soft" onClick={() => run(tr('Удаляем запись'), async () => {
                           await api.DeleteLocal(item.ID)
                           if (item.ID === state?.saved?.ID || item.ID === reviewID) clearResults()
                          setLocal(old => old.filter(h => h.ID !== item.ID))
                          setDeleting('')
                        })}>{tr('Удалить с диска')}</button>
                      </>
                    ) : (
                      <>
                        {item.Kind === 'copy' && <button className="soft" title={tr('Скопировать ссылки')}
                          aria-label={copiedEntry === item.ID ? tr('Скопировано ссылок: {0}', number(item.Links)) : tr('Скопировать ссылки: {0}', number(item.Links))}
                          onClick={() => run(tr('Копируем ссылки'), async () => {
                            await api.CopyLocal(item.ID)
                            setCopiedEntry(item.ID)
                          })}>
                          {copiedEntry === item.ID ? <Check /> : <Copy />}
                          <span>{copiedEntry === item.ID ? tr('Скопировано: {0}', number(item.Links)) : tr('Копировать')}</span>
                        </button>}
                        <button className={unfinished(item) ? 'soft resumeJob' : ''}
                          title={unfinished(item) ? tr('Открыть сохранённый поиск и проверить подключение перед продолжением') : tr('Открыть результаты')}
                          onClick={() => openLocal(item.ID)}>{unfinished(item) ? tr('К поиску') : tr('Открыть')}</button>
                        <button className="deleteEntry" title={tr('Удалить локальную запись')} onClick={() => setDeleting(item.ID)}><Trash2 /></button>
                      </>
                    )}
                  </div>
                ))}
                </> : <>
                {restoring ? <p>{tr('Проверяем вход в Spotify…')}</p> : !account ? (
                <div className="row">
                  <p>{tr('Войдите, чтобы увидеть добавленные треки и отменить перенос.')}</p>
                  {buttonConnect}
                </div>
              ) : historyLoading ? <p>{tr('Загружаем историю…')}</p> : !history.length ? (
                <p>{tr('Здесь появятся ваши переносы в Spotify.')}</p>
              ) : <>
                <div className="historyAccount">
                  <small>{tr('Аккаунт:')} {account}</small>
                  <label><input type="checkbox" checked={undoOnly} onChange={e => setUndoOnly(e.target.checked)} />{tr('Только доступные для отката')}</label>
                </div>
                {!transfers.length && <p className="empty">{tr('Нет переносов для отката.')}</p>}
                {historyPager}
                {transfers.slice(historyStart,historyStart+historySize).map((h) => (
                  <div key={h.When} className="row history">
                    <Mark spotify />
                    <div className="name">
                      <strong>{historyDate(h.When)}</strong>
                      <small>
                        {tr('Доступно для отката: {0}', number(h.Added?.length || 0))} {tr('· Уже были:')} {number(h.Existing)}
                        {h.Removed > 0 && tr(' · Обработано при откате: {0}', number(h.Removed))}
                      </small>
                      {!!h.Superseded && <small>{tr('Заменено более поздним переносом: {0}', number(h.Superseded))}</small>}
                      {!!h.Pending?.length && <small className="outstanding">{h.Removing ?
                        tr('Откат не подтверждён: {0}', number(h.Pending.length)) :
                        tr('Добавление не подтверждено: {0}', number(h.Pending.length))}</small>}
                      {!!h.Unverified?.length && <details>
                        <summary>{tr('В Spotify, без автоматического отката: {0}', number(h.Unverified.length))}</summary>
                        <p>{tr('Кто добавил эти записи, неизвестно. Проверьте их в Spotify.')}</p>
                        {h.Unverified.map((id, i) => <button key={id} onClick={() => api.OpenTrack(id)}>
                          {tr('Открыть в Spotify')} · {i + 1} <ExternalLink />
                        </button>)}
                      </details>}
                    </div>
                    {!!h.Pending?.length && <button className="soft" onClick={() => run(tr('Сверяем с Spotify'), async () => {
                      setHistory(await api.Reconcile(h.When))
                    })}>{tr('Сверить с Spotify')}</button>}
                    {!pendingWrite && !!h.Added?.length && (
                      <button className="soft" onClick={() => confirm(h.When)}>
                        <RotateCcw />
                        {tr('Откатить ·')} {number(h.Added.length)}
                      </button>
                    )}
                  </div>
                ))}
              </>}
              </>}
              </section>
            )}
            {page === 3 && (
              <section className="preferences">
                <div className="tabs">
                  {[tr('Сервисы'), tr('Поиск и перенос'), tr('Данные')].map((title, i) => {
                    const Icon = [UserRound, SlidersHorizontal, Database][i]
                    return <button key={title} aria-pressed={settingsTab === i} onClick={() => {
                      setSettingsTab(i)
                      setPurge(null)
                    }}><Icon />{title}</button>
                  })}
                </div>
                {settingsTab === 0 && <>
                  <div className="settingRow">
                    <Mark />
                    <div><h2>{tr('Яндекс Музыка')}</h2><small>{tr('Открытый плейлист, архив Яндекс ID или файл JSON. Вход не нужен.')}</small></div>
                  </div>
                  <div className="settingRow">
                    <Mark spotify />
                    <div><h2>Spotify</h2><small>{restoring ? tr('Проверяем вход…') : account ? tr('Подключён аккаунт: {0}', account) :
                      tr('Без входа можно искать ссылки через ListenBrainz и Kworb. Подключите Spotify для поиска по каталогу и добавления в «Любимые».')}</small></div>
                    {account && <>
                      <button onClick={connect}>{tr('Сменить аккаунт')}</button>
                      <button className="soft" onClick={disconnect}><Unplug />{tr('Выйти')}</button>
                    </>}
                  </div>
                  {!account && !restoring && <div className="credentials">
                    <label htmlFor="client">{tr('Client ID приложения Spotify')}</label>
                    <small>{tr('Укажите Client ID из Spotify Developer Dashboard. Владельцу приложения в режиме Personal нужен Premium.')}</small>
                    <button className="dashboardLink" onClick={() => confirm('setup')}><CircleHelp />{tr('Где взять Client ID?')}</button>
                    <form className="row config" onSubmit={event => {
                      event.preventDefault()
                      if (s.ClientID && !invalidClient) connect()
                    }}>
                      <input id="client" aria-invalid={invalidClient} aria-describedby="clientHelp" value={s.ClientID} placeholder={tr('Введите Client ID')} spellCheck={false}
                        onChange={(e) => update({ ClientID: e.target.value.trim() })} />
                      <button type="submit" className="soft" disabled={!s.ClientID || invalidClient}><Plus />{tr('Подключить')}</button>
                    </form>
                    <small id="clientHelp" className={invalidClient ? 'outstanding' : ''}>{tr('Введите Client ID, не Client Secret. Формат: 32 символа, цифры и буквы A–F.')}</small>
                    <small>{tr('Адрес перенаправления:')} <code>{callbackURL}</code></small>
                    <label className="remember">
                      <input type="checkbox" checked={!s.SessionOnly}
                        onChange={e => update({ SessionOnly: !e.target.checked })} />
                      {tr('Запоминать вход на этом компьютере')}
                    </label>
                    <small>{tr('Windows защищает данные входа в вашем профиле. Для общего компьютера можно выбрать вход на один сеанс.')}</small>
                    {storedLogin && <button className="soft" onClick={disconnect}>{tr('Удалить сохранённый вход')}</button>}
                  </div>}
                  {account && <small>{s.SessionOnly ? tr('Сеанс завершится при закрытии TunePort.') :
                    tr('Вход сохранён в профиле Windows. При выходе TunePort удалит данные авторизации.')}</small>}
                </>}
                {settingsTab === 1 && <>
                  <h2>{tr('Поиск в каталоге Spotify')}</h2>
                  <small>{tr('Для первого поиска рекомендуем сбалансированный режим. В бесплатном поиске ссылки всегда выбираются вручную.')}</small>
                  {usage?.SearchAfter && <p className="outstanding">{tr('Spotify ограничил поиск до')} {new Date(usage.SearchAfter).toLocaleString(locale)}.</p>}
                  <Options s={s} update={update} preferences />
                  <div className="options transferDefaults">
                    <h2>{tr('Копирование и экспорт TXT')}</h2>
                    <label>{tr('По умолчанию оставлять повторяющиеся ссылки')}
                      <input type="checkbox" checked={!!s.KeepDuplicates}
                        onChange={e => update({ KeepDuplicates: e.target.checked })} />
                    </label>
                    <small>{tr('Для новых списков. Повторы определяются по ссылке Spotify внутри списка. При проверке выбор можно изменить.')}</small>
                  </div>
                </>}
                {settingsTab === 2 && <>
                  <p>{tr('Коллекция и история хранятся в профиле Windows. Очистка не удаляет треки из Spotify и файлы, которые вы экспортировали.')}</p>
                  <details className="privacyInfo">
                    <summary>{tr('Какие данные передаются сервисам?')}</summary>
                    <p>{tr('Яндекс получает запросы плейлиста и треков. Для поиска обложек TunePort автоматически отправляет ID треков, в том числе из локальных списков. Из архива читается только music/likes.json. Архив и пароль остаются на компьютере.')}</p>
                    <p>{tr('Поиск в Spotify использует данные треков. Если включено уточнение, TunePort также отправляет названия и исполнителей в Deezer и iTunes.')}</p>
                    <p>{tr('При поиске без входа ListenBrainz получает названия, исполнителей и альбомы. Kworb видит запросы чартов и страниц конкретных исполнителей по ID. Сравнение выполняется на компьютере.')}</p>
                    <p>{tr('Проверка обновлений по кнопке запрашивает последний публичный релиз на GitHub без авторизации.')}</p>
                    <p>{tr('Windows защищает сохранённый вход Spotify. Файлы коллекции, истории и экспорта TunePort не шифрует.')}</p>
                  </details>
                  {!usage && !error && <p>{tr('Подсчитываем объём данных…')}</p>}
                  {!!usage?.Unindexed && <p className="outstanding">{tr('Записей без исправного индекса: {0}. Очистка истории удалит и их.',number(usage.Unindexed))}</p>}
                  {usage && (['collection','cache','covers','history','decisions'] as const).map(kind => {
                    const [title, hint, question] = dataDescriptions[kind]
                    const count = kind === 'collection' ? source.length : kind === 'history' ? usage.Entries : kind === 'covers' ? usage.Covers : kind === 'cache' ? usage.Cached : usage.Decisions
                    const bytes = kind === 'collection' ? usage.CollectionBytes : kind === 'history' ? usage.HistoryBytes : kind === 'covers' ? usage.CoverBytes : usage.CacheBytes
                    if (kind === 'decisions' && !account) return null
                    return <div key={kind} className="storageLine">
                      <div className="settingRow">
                        <div><h2>{title}</h2><small>{hint}</small></div>
                        <div className="dataCount">{kind === 'decisions' ? number(count) : size(bytes)}
                          {kind !== 'decisions' && <small>{tr('Записей:')} {number(count)}</small>}</div>
                        <button className="soft" aria-label={tr('Очистить: {0}', title)} disabled={!count}
                          onClick={() => setPurge(kind)}>{tr('Очистить')}</button>
                      </div>
                      {purge === kind && <div className="purge">
                        <p>{question}</p>
                        <div className="row">
                          <button onClick={() => setPurge(null)}>{tr('Отмена')}</button>
                          <button className="soft" onClick={() => run(tr('Очищаем данные'), async () => {
                            await api.ClearData(kind)
                            setPurge(null)
                            if (kind === 'collection') {
                              showCollection(null)
                              if (!state?.saved) clearResults()
                              setLink('')
                            }
                            if (kind === 'history') { setLocal([]); clearResults() }
                            if (kind === 'covers') setCovers({})
                            setUsage(await api.DataUsage(s.ClientID))
                          })}><Trash2 />{kind === 'history' ? tr('Удалить историю') : tr('Подтвердить очистку')}</button>
                        </div>
                      </div>}
                    </div>
                  })}
                  <button className="soft" onClick={() => navigation(2)}><History />{tr('Открыть историю')}</button>
                </>}
                <footer>
                  {changed ? <small role="status">{!validBudget(s.Budget) ? tr('Проверьте лимит в разделе «Поиск и перенос»') :
                    tr('Есть несохранённые изменения')}</small> :
                    <button className="aboutLink" onClick={() => confirm('about')}>{tr('О программе')} · {version}</button>}
                  {changed && <button onClick={() => {setS(savedValues); setSavedSettings(false)}}>{tr('Отменить правки')}</button>}
                  <button
                    className="primary"
                    disabled={!changed || !validBudget(s.Budget) || invalidClient}
                    onClick={() =>
                      run(tr('Сохраняем'), async () => {
                        await api.SaveSettings(s)
                        setSavedValues(s)
                        setSavedSettings(true)
                      })
                    }
                  >
                    {savedSettings ? tr('Сохранено') : tr('Сохранить')}
                    <Check />
                  </button>
                </footer>
              </section>
            )}
          </div>
        </div>
      </main>
      {(busy || dialog) && (
        <div className="overlay">
          <div ref={modal} tabIndex={-1} role="dialog" aria-modal="true" className={busy === searching || dialog === 'paused' ? 'modal searchModal' : 'modal'}>
            {busy === searching || dialog === 'paused' ? (
              <SearchProgress key={dialog} retryAt={quotaUntil} stop={stop} stats={stats} tracks={progressTracks} wait={spotifyWait}
                budget={s.Budget} budgetReached={dialog === 'paused' && !!state?.BudgetReached}
                paused={dialog === 'paused'} resume={start}
                review={() => { confirm(''); if (!state?.Complete) state?.saved ? navigation(2) : next(1) }} />
            ) : dialog === 'exportReview' ? (
              <div className="guide exportSelection">
                <h2>{tr('Экспорт результатов')}</h2>
                <p>{tr('Фильтры и страницы не влияют на экспорт. Файлы содержат данные коллекции и сохраняются без шифрования.')}</p>
                <button className="soft" autoFocus onClick={() => output('draft')}><FileJson />{tr('Черновик с выбором · JSONL')}</button>
                <button className="soft" disabled={!chosen} onClick={() => output('txt')}><Link2 />{tr('Выбранные ссылки · TXT (')}{number(totalLinks)})</button>
                <button className="soft" onClick={() => exportFree('results')}><ExternalLink />{tr('Проверка в браузере · HTML')}</button>
                <button className="soft" disabled={!missing} onClick={() => output('missing')}><Download />{tr('Без вариантов · JSON (')}{number(missing)})</button>
                <button className="soft" disabled={!undecided} onClick={() => output('undecided')}><Download />{tr('Вариант не выбран · JSON (')}{number(undecided)})</button>
                <button onClick={() => confirm('')}>{tr('Отмена')}</button>
              </div>
            ) : dialog === 'exportSelection' ? (
              <div className="guide exportSelection">
                <h2>{tr('Экспорт выбранных треков')}</h2>
                <p>{tr('Всего:')} {number(selectedCount)}{tr('. Сохраним в порядке Яндекс Музыки, включая выбранные треки вне фильтра.')}</p>
                <button className="soft" autoFocus onClick={() => run(tr('Сохраняем файл'), async () => setExportPath(await api.Export(selected())))}>
                  <FileJson />{tr('Коллекция для TunePort · JSON')}
                </button>
                <button className="soft" onClick={() => exportFree('source')}>
                  <ExternalLink />{tr('Ручной поиск в браузере · HTML')}
                </button>
                <button onClick={() => confirm('')}>{tr('Отмена')}</button>
              </div>
            ) : dialog === 'license' || dialog === 'notices' ? (
              <>
                <h2>{dialog === 'license' ? 'GPL-3.0-only' : tr('Сторонние компоненты')}</h2>
                <Suspense fallback="…"><Licenses thirdParty={dialog === 'notices'} /></Suspense>
                <button autoFocus className="soft" onClick={() => confirm('about')}>{tr('Назад')}</button>
              </>
            ) : dialog === 'about' ? (
              <div className="aboutTunePort">
                <img src="/tuneport.png" width="56" height="56" alt="" />
                <h2>TunePort · {version}</h2>
                <p>{tr('Перенос коллекций из Яндекс Музыки в Spotify.')}</p>
                <div className="updateCheck">
                  <button className="soft" disabled={!api || release.Status === 'checking'} onClick={checkUpdates}>
                    {release.Status === 'checking' ? <LoaderCircle className="spin" /> : <RotateCcw />}
                    {release.Status === 'checking' ? tr('Проверяем GitHub…') : tr('Проверить обновления')}
                  </button>
                  <div role="status">
                    {release.Status === 'available' && <>
                      <strong>{tr('Доступна версия {0}', release.Version)}</strong>
                      <button className="dashboardLink" onClick={() => window.runtime.BrowserOpenURL(
                        `https://github.com/Krusha24/TunePort/releases/tag/v${release.Version}`
                      )}>{tr('Открыть релиз на GitHub')} <ExternalLink /></button>
                    </>}
                    {release.Status === 'current' && tr('Обновлений нет')}
                    {release.Status === 'unavailable' && tr('Публичный релиз пока недоступен.')}
                    {release.Status === 'limited' && tr('GitHub ограничил запросы. Попробуйте позже.')}
                    {release.Status === 'failed' && tr('Не удалось проверить обновления. Проверьте подключение и повторите попытку.')}
                  </div>
                </div>
                <div>© 2026 Krusha24</div>
                <button className="dashboardLink" onClick={() => window.runtime.BrowserOpenURL('https://github.com/Krusha24')}>
                  {tr('Автор на GitHub')} <ExternalLink />
                </button>
                <button className="dashboardLink" onClick={() => confirm('license')}>
                  {tr('Лицензия кода')} · GPL-3.0-only <ChevronRight />
                </button>
                <button className="dashboardLink" onClick={() => confirm('notices')}>
                  {tr('Сторонние компоненты')} <ChevronRight />
                </button>
                <small>{tr('Программа предоставляется без гарантий.')}</small>
                <p>{tr('Логотипы музыкальных сервисов принадлежат их правообладателям.')}</p>
                <button autoFocus className="soft" onClick={() => confirm('')}>{tr('Закрыть')}</button>
              </div>
            ) : dialog === 'guide' || dialog === 'setup' ? (
              <div className="guide">
                {dialog === 'guide' ? <>
                  <h2>{tr('Как перенести музыку?')}</h2>
                  <ol>
                    <li><b>{tr('Загрузите треки.')}</b> {tr('Вставьте ссылку на открытый плейлист. Для «Мне нравится» понадобится архив Яндекс ID.')}</li>
                    <li><b>{tr('Выберите треки.')}</b> {tr('Подключите Spotify для поиска по каталогу или нажмите «Без входа». Во втором случае найдётся только часть записей.')}</li>
                    <li><b>{tr('Проверьте совпадения.')}</b> {tr('Отметьте нужные версии треков.')}</li>
                    <li><b>{tr('Для плейлиста:')}</b> {tr('Нажмите «Скопировать ссылки» и вставьте их в пустой плейлист Spotify для Windows через Ctrl+V.')}</li>
                    <li><b>{tr('Для «Любимых»:')}</b> {tr('Если доступна кнопка «В „Любимые“», нажмите её и подтвердите добавление в аккаунт Spotify.')}</li>
                  </ol>
                  <button autoFocus className="primary" onClick={() => confirm('')}>{tr('Понятно')}</button>
                </> : <SpotifySetup settings={s} back={() => confirm('')} submit={signIn} />}
              </div>
            ) : dialog === 'bulk' ? (
              <BulkReview rows={results} choices={choices} marks={marks}
                filtered={query.trim() || provider !== 'all' || reviewFilter !== 'all' ? visible : null}
                cancel={() => confirm('')} apply={applyBulk} />
            ) : dialog === 'free' ? (
              <>
                <h2>{tr('Без входа в Spotify')}</h2>
                <p>{tr('ListenBrainz может найти лишь часть треков. Проверьте ссылки в Spotify перед выбором.')}</p>
                <p>{account ? tr('Чтобы найти больше треков, вернитесь к списку и нажмите «Найти в Spotify».') :
                  tr('Чтобы найти больше треков, укажите Client ID приложения Spotify в настройках и подключите аккаунт.')}</p>
                <p>{tr('При нажатии «Найти ссылки» TunePort отправит в ListenBrainz названия треков, исполнителей и альбомов. Выбрано треков:')} {number(selectedCount)}.</p>
                <div className="row freeActions">
                  <button className="soft" onClick={() => review(false)}>{tr('Вставить ссылки вручную')}</button>
                  <button autoFocus onClick={() => confirm('')}>{tr('Отмена')}</button>
                  <button className="primary" onClick={() => review(false, true)}>{tr('Найти ссылки')}</button>
                </div>
              </>
            ) : busy ? (
              <>
                {busy === tr('Добавляем треки') ? <Route phase="moving" /> : <LoaderCircle className="spin" />}
                <h2>{busy}</h2>
                {progress.total > 0 && (
                  <>
                    <progress value={progress.done} max={progress.total} />
                    <small>
                      {progress.done} {tr('из')} {progress.total}{' '}
                      {progress.calls > 0 && tr('· Запросов: {0}', progress.calls)}
                    </small>
                  </>
                )}
                <p>{message(progress.label)}</p>
                {busy !== tr('Сохраняем') && <button className="soft" onClick={() => stop().catch(e => warn(String(e)))}>
                  <Pause />
                  {tr('Остановить')}
                </button>}
              </>
            ) : (
              <>
                <h2>{dialog === 'save' ? tr('Добавить {0} в любимые треки?', chosen) : tr('Откатить перенос?')}</h2>
                <p>
                  {dialog === 'save'
                    ? tr('Аккаунт: {0}. Уже сохранённые треки пропустим.', account)
                    : tr('Аккаунт: {0}. Из любимых треков будут удалены только записи, добавленные переносом {1}. К удалению: {2}.', account, historyDate(dialog), history.find((h) => h.When === dialog)?.Added?.length)}
                </p>
                <div className="row">
                  <button autoFocus onClick={() => confirm('')}>{tr('Отмена')}</button>
                  <button
                    className="primary"
                    onClick={() =>
                      dialog === 'save'
                        ? run(tr('Добавляем треки'), async () => finish(await api.Transfer(choices)), chosen)
                        : run(tr('Отменяем перенос'), async () => {
                            try {
                              await api.Undo(dialog)
                            } finally {
                              if (finished?.When === dialog) finish(null)
                              setHistory((await api.History()) || [])
                            }
                          })
                    }
                  >
                    {dialog === 'save' ? tr('Добавить') : tr('Удалить')}
                  </button>
                </div>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
createRoot(document.getElementById('root')!).render(<App />)
