import { useI18n } from '@console/i18n'
import brandMark from '../brand-mark.svg'

export function WorkbenchBrand({ full = false }: { full?: boolean }) {
  const { t } = useI18n()
  return <>
    <img src={brandMark} width={22} height={22} alt="" />
    <span>Facetivo{full ? ` ${t('nav.workbench')}` : ''}</span>
  </>
}
