import { useI18n } from '@console/i18n'
import { BrandMark } from '@console/components/icons'

export function WorkbenchBrand({ full = false }: { full?: boolean }) {
  const { t } = useI18n()
  return <>
    <BrandMark size={full ? 24 : 30} />
    {full ? <span>Facetivo {t('nav.workbench')}</span> : <span className="brand-text">
      <span className="brand-name">Facetivo</span>
      <span className="brand-sub">{t('nav.workbench')}</span>
    </span>}
  </>
}
