import { useState } from 'react'
import type { Result, ReviewMark } from './api'
import { locale, tr } from './i18n'

export const undoable = (mark: ReviewMark) => mark === 'last' || mark === 'lastLegacy'

export function BulkReview({ rows, choices, marks, filtered, cancel, apply }: {
  rows: Result[]
  choices: string[]
  marks: ReviewMark[]
  filtered: { i: number }[] | null
  cancel: () => void
  apply: (positions: number[]) => void
}) {
  const [whole, setWhole] = useState(!filtered)
  const [first, setFirst] = useState(false)
  const [acceptLegacy, setAcceptLegacy] = useState(false)
  const positions: number[] = []
  let multiple = 0, legacy = 0
  function consider(i: number) {
    const row = rows[i], candidates = row.candidates
    if (choices[i] || marks[i] === 'skip' || row.pending || !candidates?.length) return
    if (!candidates.every(c => c.origin === 'ListenBrainz' || c.origin === 'Kworb')) return
    if (candidates.length > 1 && !first) return
    if (marks[i] === 'legacy') {
      legacy++
      if (!acceptLegacy) return
    }
    if (candidates.length > 1) multiple++
    positions.push(i)
  }
  if (filtered && !whole) filtered.forEach(({ i }) => consider(i))
  else rows.forEach((_, i) => consider(i))

  const count = positions.length.toLocaleString(locale)
  return <div className="bulkReview">
    <h2>{tr('Массовый выбор')}</h2>
    {filtered && <label>{tr('Где выбрать')}
      <select value={whole ? 'all' : 'filter'} onChange={e => {
        setWhole(e.target.value === 'all')
        setAcceptLegacy(false)
      }}>
        <option value="filter">{tr('По фильтру · все страницы')} ({filtered.length.toLocaleString(locale)})</option>
        <option value="all">{tr('Весь список')} ({rows.length.toLocaleString(locale)})</option>
      </select>
    </label>}
    <label><input type="radio" name="bulk" checked={!first} onChange={() => {setFirst(false); setAcceptLegacy(false)}} />
      {tr('Только если вариант один')}</label>
    <label><input type="radio" name="bulk" checked={first} onChange={() => {setFirst(true); setAcceptLegacy(false)}} />
      {tr('Первый вариант для каждого трека')}</label>
    {!!legacy && <label className="legacyWarning">
      <input type="checkbox" checked={acceptLegacy} onChange={e => setAcceptLegacy(e.target.checked)} />
      {tr('Включить позиции из старой истории ({0}). Среди них могут быть ручные пропуски.', legacy.toLocaleString(locale))}
    </label>}
    <div role="status">
      <strong>{tr('Будет выбрано: {0}', count)}</strong>
      {!!multiple && <small>{tr('Из них с несколькими вариантами: {0}', multiple.toLocaleString(locale))}</small>}
    </div>
    <p>{tr('Сохранённые решения и отмеченные пропуски не изменятся.')}</p>
    <p className="outstanding">{tr('Даже единственная ссылка может вести на другую запись. Проверьте выбор перед копированием.')}</p>
    <div className="row">
      <button autoFocus onClick={cancel}>{tr('Отмена')}</button>
      <button className="primary" disabled={!positions.length}
        onClick={() => apply(positions)}>{tr('Выбрать')} · {count}</button>
    </div>
  </div>
}
