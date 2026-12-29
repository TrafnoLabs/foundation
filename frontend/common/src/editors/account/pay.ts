import { AppCatalog } from '../../services/AppCatalog.ts'

// Goes to Stripe's page to pay for the Personal plan, in this tab: the page
// leads back to Account › Tenants (forge 79b-3)
export async function pay(tenantId: string, item: string): Promise<void> {
  const { url } = await AppCatalog.payPersonal(tenantId, item)
  window.location.assign(url)
}
