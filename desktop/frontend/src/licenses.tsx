/// <reference types="vite/client" />
import license from '../../../LICENSE?raw'
import notices from '../../../THIRD_PARTY_NOTICES.txt?raw'

export default function Licenses({ thirdParty }: { thirdParty: boolean }) {
  return <pre className="licenseText" tabIndex={0} lang="en">{thirdParty ? notices : license}</pre>
}
