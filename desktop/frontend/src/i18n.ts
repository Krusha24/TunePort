import { english } from './english'

export type Language = 'system' | 'ru' | 'en'

export function preference(): Language {
  const saved = localStorage.getItem('language')
  return saved === 'ru' || saved === 'en' ? saved : 'system'
}

function resolve(value: Language) {
  return value === 'system' ? (/^ru(?:-|$)/i.test(navigator.language) ? 'ru' : 'en') : value
}

export let language = resolve(preference())
export let locale = language === 'ru' ? 'ru-RU' : 'en-US'
export let collator = new Intl.Collator(locale, { numeric: true, sensitivity: 'base' })

export function changeLanguage(value: Language) {
  localStorage.setItem('language', value)
  language = resolve(value)
  locale = language === 'ru' ? 'ru-RU' : 'en-US'
  collator = new Intl.Collator(locale, { numeric: true, sensitivity: 'base' })
}

export function tr(key: keyof typeof english, ...params: unknown[]): string {
  const text = language === 'ru' ? key : english[key]
  return text.replace(/\{(\d+)\}/g, (_, i) => String(params[i] ?? ''))
}

// Only translate application messages, never catalog or account fields.
const backend: Record<string, string> = {
  'Проверьте Client ID Spotify: нужны 32 символа, цифры и буквы A–F.': 'Check your Spotify Client ID. Use 32 characters: digits and letters A–F.',
  'Яндекс вернул неполные данные. Повторите попытку позже.': 'Yandex returned incomplete data. Try again later.',
  'Размер одной записи превышает 4 МиБ': 'One entry exceeds 4 MiB.',
  'Лимит запуска исчерпан. Продолжите поиск после снятия ограничения Spotify.': 'Request budget exhausted. Resume once Spotify allows requests again.',
  'Spotify вернул неполные данные. Повторите поиск позже.': 'Spotify returned incomplete data. Try searching again later.',
  'Различаются номера в названии или имени исполнителя': 'Different numbers in the title or artist name.',
  'Откройте «История → Spotify» и сверьте незавершённый перенос.': 'Open History → Spotify and check the unfinished transfer against Spotify.',
  'Бюджет: от 2 до 20 000 запросов': 'Set a limit of 2 to 20,000 requests.',
  'Неизвестный режим': 'Unknown search mode.',
  'Дождитесь завершения текущей операции': 'Wait for the current operation to finish.',
  'Слишком много обложек за один запрос': 'Too many covers in one request.',
  'Неверный ID трека': 'Invalid track ID.',
  'Не удалось открыть файл коллекции': 'Could not open the collection file.',
  'Сначала подключите Spotify': 'Connect Spotify first.',
  'Аккаунт изменился. Подключите Spotify заново': 'The account changed. Reconnect Spotify.',
  'Выберите треки для поиска': 'Select tracks to search for.',
  'Достигнут лимит запросов на запуск в TunePort. Продолжите поиск с новым лимитом.': 'TunePort reached its request limit. Resume to start a new run.',
  'Spotify временно ограничил запросы. Прогресс сохранён.': 'Spotify temporarily limited requests. Progress saved.',
  'Коллекция изменилась': 'The collection has changed.',
  'Не удалось прочитать трек из коллекции': 'Could not read a track in the collection.',
  'Не удалось прочитать файл коллекции': 'Could not read the collection file.',
  'Размер коллекции превышает 32 МиБ': 'The collection exceeds 32 MiB.',
  'Нужен JSON со списком треков TunePort': 'Choose a JSON file containing a TunePort track list.',
  'В коллекции больше 100 000 позиций': 'The collection exceeds 100,000 tracks.',
  'Не найдены названия треков и исполнители': 'No track titles or artists found.',
  'Не удалось прочитать сохранённую коллекцию': 'Could not read the saved collection.',
  'Не удалось восстановить выделение треков': 'Could not restore track selection.',
  'Неизвестный тип данных': 'Unknown data type.',
  'Обновите результаты поиска': 'Refresh your search results.',
  'Неизвестный источник экспорта': 'Unknown export source.',
  'Укажите имя с расширением .html': 'Use a file name ending in .html.',
  'Выбран неизвестный трек': 'Unknown track selected.',
  'Выберите хотя бы одну запись': 'Select at least one track.',
  'Сохраняем в Spotify': 'Saving to Spotify',
  'Нет такого переноса для подключённого аккаунта': 'Transfer not found for the connected account.',
  'Неизвестная запись истории': 'Unknown history entry.',
  'Лишние данные в сохранённом списке': 'Unexpected data in the saved list.',
  'Нет выбранных треков': 'No tracks selected.',
  'Некорректный размер данных входа': 'Invalid sign-in data size.',
  'Откройте список для ручной проверки': 'Open a list for manual review.',
  'Не удалось загрузить чарты Kworb. Повторите поиск позже. Прежние результаты сохранены.': 'Could not load Kworb charts. Try again later. Previous results were saved.',
  'Недоступная позиция': 'Track unavailable.',
  'Нужна ссылка open.spotify.com/track/… или URI spotify:track:…': 'Enter an open.spotify.com/track/… link or a spotify:track:… URI.',
  'Эта запись недоступна для аккаунта': 'This track is unavailable for this account.',
  'Запись недоступна или не найдена среди вариантов': 'The track is unavailable or missing from the matches.',
  'В этой группе нет треков для экспорта': 'There are no tracks to export in this group.',
  'Ссылки скопированы, но не удалось сохранить историю': 'Links copied, but history could not be saved.',
  'Неизвестный формат': 'Unknown format.',
  'Не удалось удалить сохранённый вход Spotify': 'Could not remove the saved Spotify sign-in.',
  'Windows не удалось защитить вход. Выберите вход на один сеанс': 'Windows could not protect your sign-in. Choose a temporary session.',
  'Не удалось прочитать сохранённый вход. Войдите в Spotify заново': 'Could not read saved sign-in data. Sign in to Spotify again.',
  'Client ID изменился. Войдите в Spotify заново': 'Client ID changed. Sign in to Spotify again.',
  'Операция уже выполняется': 'An operation is already in progress.',
  'Spotify не разрешил сохранить вход. Выберите вход на один сеанс': 'Spotify did not allow saved sign-in. Choose a temporary session.',
  'Не удалось открыть архив Яндекса. Проверьте пароль и целостность файла': 'Could not open the Yandex archive. Check the password and file integrity.',
  'В архиве нет music/likes.json. Запросите в Яндекс ID данные сервиса «Музыка»': 'The archive has no music/likes.json. Request your Music data from Yandex ID.',
  'Список отметок превышает 32 МиБ': 'The liked tracks list exceeds 32 MiB.',
  'Не удалось прочитать список отметок Яндекса': 'Could not read Yandex likes.',
  'В архиве больше 100 000 отметок треков': 'The archive contains more than 100,000 likes.',
  'В архиве нет понравившихся треков': 'No liked tracks found in this archive.',
  'нужна полная ссылка https://music.yandex.ru/playlists/… или /users/…/playlists/…': 'Enter a full https://music.yandex.ru/playlists/… or https://music.yandex.ru/users/…/playlists/… link.',
  'Яндекс не вернул список треков. Возможно, плейлист закрыт': 'Yandex returned no tracks. The playlist may be private.',
  'Не удалось связаться с Яндекс Музыкой. Проверьте подключение и повторите попытку': 'Could not reach Yandex Music. Check your connection and retry.',
  'Яндекс не разрешил доступ. Проверьте права приложения или доступность плейлиста по ссылке': 'Yandex denied access. Check app permissions or playlist sharing.',
  'список не найден, удалён или недоступен по ссылке': 'Playlist missing, deleted or not shared.',
  'Яндекс ограничил частоту запросов. Повторите позже': 'Yandex rate limit reached. Try again later.',
  'Spotify отозвал доступ. Войдите снова': 'Spotify revoked access. Sign in again.',
  'Не удалось обновить вход в Spotify. Проверьте подключение и повторите попытку': 'Could not refresh Spotify sign-in. Check your connection and retry.',
  'нужен Spotify Client ID': 'Enter your Spotify Client ID.',
  'время для входа истекло': 'Sign-in timed out.',
  'вход отменён': 'Sign-in canceled.',
  'не удалось подтвердить вход в Spotify': 'Could not verify Spotify sign-in.',
  'Spotify отказал в доступе к профилю (HTTP 403). Проверьте подключение и доступность Spotify в вашем регионе. Если используете VPN, убедитесь, что он работает и для TunePort. Проверьте аккаунт в браузере, Client ID и разрешения в Spotify Dashboard.': 'Spotify denied profile access (HTTP 403). Check your connection and whether Spotify is available in your region. If you use a VPN, make sure it also covers TunePort. Check the account in your browser, your Client ID and access permissions in Spotify Dashboard.',
  'достигнут заданный предел запросов': 'Request limit reached.',
  'запись Spotify недоступна': 'Spotify track unavailable.',
  'Не удалось связаться со Spotify. Проверьте подключение и повторите попытку': 'Could not reach Spotify. Check your connection and retry.',
  'Spotify не вернул ID аккаунта': 'Spotify returned no account ID.',
  'неверный Spotify ID': 'Invalid Spotify ID.',
  'неверный ID альбома': 'Invalid album ID.',
  'ошибка пагинации альбома': 'Could not load more album tracks.',
  'ожидается от 1 до 40 треков': 'Expected 1 to 40 tracks.',
  'неверный ID трека': 'Invalid track ID.',
  'неполный ответ о сохранённых треках': 'Incomplete response for saved tracks.',
  'Spotify не подтвердил состояние библиотеки': 'Spotify could not confirm the library status.',
  'неверный размер контрольной точки': 'Invalid saved progress size.',
  'Ручное подтверждение': 'Manual confirmation',
  'В чартах нет вариантов. Можно вставить ссылку вручную.': 'No chart matches. Paste a link manually.',
  'Kworb · Проверьте исполнителей и версию в Spotify': 'Kworb · Check artists and version in Spotify',
  'ISRC · кэш': 'ISRC · cached',
  'Нет названия или артиста': 'Missing title or artist',
  'Сохранённый выбор': 'Saved choice',
  'Издания с одним ISRC отличаются больше чем на 5 с': 'Releases with the same ISRC differ by more than 5 seconds.',
  'Несколько близких совпадений': 'Several close matches',
  'ListenBrainz вернул неполный или некорректный ответ': 'Incomplete or invalid response from ListenBrainz.',
  'Нет ссылок в ListenBrainz. Можно вставить ссылку вручную.': 'No links on ListenBrainz. Paste a link manually.',
  'ListenBrainz · Проверьте запись в Spotify перед выбором': 'ListenBrainz · Check the track in Spotify before selecting it',
  'Вероятно, концертная запись: совпали альбом и длительность, но в источнике нет Live': 'Possibly live: album and duration match, but the original has no Live label.',
  'Разница длительности больше 5 с': 'Duration differs by more than 5 seconds',
  'Разные версии записи': 'Different recording versions',
  'Вариант имени требует подтверждения по названию и альбому или длительности': 'Artist alias needs confirmation by title and album or duration',
  'Проверьте исполнителя': 'Check the artist',
  'Различается состав исполнителей': 'Different artist lineup',
  'Проверьте название': 'Check the title',
  'Низкое сходство метаданных': 'Few matching details',
  'Слишком большой черновик. Допустимо до 128 МиБ и 100 000 позиций': 'Draft exceeds 128 MiB or 100,000 tracks.',
  'Ожидается файл результатов TunePort results-*.jsonl': 'Choose a TunePort results file (.jsonl).',
  'Не удалось прочитать черновик. Размер одной записи не должен превышать 4 МиБ': 'Could not read draft. Each entry must be at most 4 MiB.',
  'В файле нет результатов': 'No results in the file.',
  'Проверьте список треков': 'Check the track list.',
}

export function message(text?: string): string {
  if (text?.startsWith('Error: ')) text = text.slice(7)
  if (!text || language === 'ru') return text || ''
  if (Object.hasOwn(backend, text)) return backend[text]
  if (Object.hasOwn(english, text)) return english[text as keyof typeof english]
  const stopped = /^Поиск без входа остановлен: (.*)\. Повторите поиск — готовые ответы сохранены на 24 часа$/.exec(text)
  if (stopped) return `Search stopped: ${message(stopped[1])} Retry within 24 hours to reuse cached results.`
  const lookup = 'загрузка сведений о треках: '
  if (text.startsWith(lookup)) return `Loading track details: ${message(text.slice(lookup.length))}`
  return text.replace(/^Ожидается расширение /, 'Expected file extension: ')
    .replace(/^неполный ответ Яндекса: (\d+) из (\d+) записей/, 'Incomplete Yandex response: $1 of $2 tracks')
    .replace(/^Некорректный ID трека в записи /, 'Invalid track ID in entry ')
    .replace(/^Некорректная дата добавления в записи /, 'Invalid date in entry ')
    .replace(/^нет ID у записи №/, 'Missing ID in entry ')
    .replace(/^неверный ID в позиции /, 'Invalid ID at position ')
    .replace(/^Некорректный трек в позиции /, 'Invalid track at position ')
    .replace(/^Нет типа отметки в записи /, 'Missing like type in entry ')
    .replace(/^формат ответа: /, 'Invalid response: ')
    .replace(/^Яндекс Музыка: HTTP /, 'Yandex Music: HTTP ')
    .replace(/^библиотека Spotify: HTTP /, 'Spotify library: HTTP ')
    .replace(/^(лимит частоты|квота Spotify); продолжить после /, 'Spotify limit reached. Resume after ')
}
