import { mcpTranslations } from './mcpTranslations';
import { interfaceTranslations } from './interfaceTranslations';
import { loginTranslations } from './loginTranslations';
import { tenantMemberTranslations } from './tenantMemberTranslations';
import { tenantInvitationTranslations } from './tenantInvitationTranslations';
import { tenantSettingsTranslations } from './tenantSettingsTranslations';
import { tenantPreferenceTranslations } from './tenantPreferenceTranslations';
import { platformTenantTranslations } from './platformTenantTranslations';
import { commonControlTranslations } from './commonControlTranslations';
import { workspaceTranslations } from './workspaceTranslations';
import { aiTaskTranslations } from './aiTaskTranslations';
import { aiPromptTranslations } from './aiPromptTranslations';
import { sharedCopyTranslations } from './sharedCopyTranslations';
import { aiWorkspaceTranslations } from './aiWorkspaceTranslations';
import { collectShopTranslations } from './collectShopTranslations';
import { settingsWorkspaceTranslations } from './settingsWorkspaceTranslations';
import { orderTranslations } from './orderTranslations';
import { dashboardTranslations } from './dashboardTranslations';
import { inventoryEffectsTranslations } from './inventoryEffectsTranslations';
import { financeTranslations } from './financeTranslations';
import { productTranslations } from './productTranslations';
import { siteTranslations } from './siteTranslations';
import { customerTaskCenterTranslations } from './customerTaskCenterTranslations';
import { inventoryWarehouseTranslations } from './inventoryWarehouseTranslations';
import { procurementTranslations } from './procurementTranslations';
import { remainingUiTranslations } from './remainingUiTranslations';
import { sharedGapTranslations } from './sharedGapTranslations';
import { rootUiTranslations } from './rootUiTranslations';
import { productGapTranslations } from './productGapTranslations';
import { orderProcurementGapTranslations } from './orderProcurementGapTranslations';

type Catalog = Record<string, readonly string[]>;

// Later tables win, matching the original source dictionary precedence.
export function businessCatalog(): Catalog {
  return Object.assign(Object.create(null),
    interfaceTranslations, loginTranslations, tenantMemberTranslations,
    tenantInvitationTranslations, tenantSettingsTranslations, tenantPreferenceTranslations,
    platformTenantTranslations, commonControlTranslations, workspaceTranslations,
    aiTaskTranslations, aiPromptTranslations, sharedCopyTranslations,
    aiWorkspaceTranslations, collectShopTranslations, settingsWorkspaceTranslations,
    orderTranslations, dashboardTranslations, inventoryEffectsTranslations,
    financeTranslations, siteTranslations, customerTaskCenterTranslations,
    productTranslations, inventoryWarehouseTranslations, procurementTranslations,
    remainingUiTranslations, sharedGapTranslations, rootUiTranslations,
    productGapTranslations, orderProcurementGapTranslations, mcpTranslations,
  );
}

// Avoid escaping thousands of JSON string quotes inside the JS literal.
// Fall back per column for arbitrary content, including the separator.
function encodeColumn(values: string[]) {
  return values.length && !values.some((value) => value.includes('^'))
    ? '^' + values.join('^')
    : JSON.stringify(values);
}

function decodeColumn(value: string): string[] {
  return value.startsWith('^') ? value.slice(1).split('^') : JSON.parse(value);
}

export function packCatalog(rows: Catalog): string[] {
  const keys = Object.keys(rows);
  return [encodeColumn(keys), ...[0, 1, 2, 3, 4].map((column) =>
    encodeColumn(keys.map((key) => {
      const value = rows[key][column];
      if (typeof value !== 'string') throw new Error('Incomplete translation for ' + key);
      return value;
    })),
  )];
}

export function columnLookup(packed: string[]) {
  const index = new Map<string, number>();
  const keys = decodeColumn(packed[0]);
  keys.forEach((key, i) => index.set(key, i));
  const languages: string[][] = [];
  return (source: string, column: number): string | undefined => {
    const i = index.get(source);
    if (i === undefined) return undefined;
    languages[column] ??= decodeColumn(packed[column + 1]);
    return languages[column][i];
  };
}
