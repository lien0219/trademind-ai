import fs from 'node:fs';

export const ENVIRONMENT_PROFILES = [
  'development', 'demo', 'performance', 'test', 'staging', 'production',
];
export const PREPRODUCTION_APP_ENV = 'staging';

export const DISABLED_CAPABILITY_KEYS = [
  'REAL_DOUYIN_ENABLED',
  'REAL_PLATFORM_READ',
  'REAL_PLATFORM_WRITE',
  'REAL_INVENTORY_READ',
  'REAL_INVENTORY_WRITE',
  'INVENTORY_MUTATION_ENABLED',
  'AUTO_INVENTORY_SYNC',
  'AUTO_RETRY',
  'INVENTORY_SYNC_AUTO_RETRY',
  'INVENTORY_SYNC_BACKGROUND_WORKER_ENABLED',
  'INVENTORY_SYNC_NETWORK_ACCESS',
  'COLLECT_QUEUE_ENABLED',
  'COLLECT_AUTO_RETRY_ENABLED',
  'COLLECT_BATCH_RETRY_ON_TIMEOUT',
  'IMAGE_QUEUE_ENABLED',
  'IMAGE_AUTO_RETRY_ENABLED',
  'ORDER_SYNC_QUEUE_ENABLED',
  'PRODUCT_PUBLISH_QUEUE_ENABLED',
  'INVENTORY_SYNC_QUEUE_ENABLED',
  'WORKER_HEARTBEAT_ENABLED',
  'WORKER_REAPER_ENABLED',
  'TASK_ALERT_SCAN_ENABLED',
  'DOUYIN_WRITE_ENABLED',
  'AUTO_LISTING_ENABLED',
];

const L0_DISABLED_FLAGS = [
  ...DISABLED_CAPABILITY_KEYS,
  'PLATFORM_OFFLINE_OAUTH_ENABLED',
  'PLATFORM_REAL_PROVIDER_ENABLED',
  'PLATFORM_REAL_NETWORK_ENABLED',
  'PLATFORM_REAL_CREDENTIALS_ENABLED',
  'PLATFORM_REAL_INVENTORY_READ_ENABLED',
  'PLATFORM_REAL_PRODUCT_DRAFT_WRITE_ENABLED',
  'PLATFORM_INVENTORY_MUTATION_ENABLED',
  'PLATFORM_BACKGROUND_WORKER_ENABLED',
  'PLATFORM_AUTOMATIC_RETRY_ENABLED',
];
const APPLICATION_IMAGES = [
  ['backend', 'PREPRODUCTION_API_IMAGE', 'PREPRODUCTION_PREVIOUS_API_IMAGE'],
  ['admin', 'PREPRODUCTION_ADMIN_IMAGE', 'PREPRODUCTION_PREVIOUS_ADMIN_IMAGE'],
  ['collector', 'PREPRODUCTION_COLLECTOR_IMAGE', 'PREPRODUCTION_PREVIOUS_COLLECTOR_IMAGE'],
];
const SECRET_REFERENCES = [
  'PREPRODUCTION_DB_PASSWORD_REF', 'PREPRODUCTION_REDIS_PASSWORD_REF', 'PREPRODUCTION_APP_MASTER_KEY_REF',
  'PREPRODUCTION_JWT_SECRET_REF', 'PREPRODUCTION_COLLECTOR_SERVICE_TOKEN_REF',
];
const DIGEST_REFERENCE = /^ghcr\.io\/lien0219\/trademind@sha256:[0-9a-f]{64}$/u;

const REQUIRED_KEYS = [
  'APP_ENV', 'PREPRODUCTION_ENVIRONMENT_PURPOSE', 'PREPRODUCTION_DEPLOYMENT_ID', 'PLATFORM_CAPABILITY_LEVEL',
  'ADMIN_PUBLIC_URL', 'API_PUBLIC_URL',
  'PRODUCTION_ADMIN_PUBLIC_URL', 'PRODUCTION_API_PUBLIC_URL',
  'DB_DRIVER', 'DB_NAME', 'DB_USER', 'PREPRODUCTION_DATABASE_PURPOSE', 'PREPRODUCTION_DATABASE_ID',
  'PRODUCTION_DATABASE_ID', 'PREPRODUCTION_TEST_DATABASE_ID',
  'PREPRODUCTION_REDIS_PURPOSE', 'PREPRODUCTION_REDIS_ID', 'PRODUCTION_REDIS_ID', 'PREPRODUCTION_TEST_REDIS_ID',
  'AUTH_SESSION_MODE', 'AUTH_SECURE_COOKIE', 'AUTH_COOKIE_DOMAIN',
  'PRODUCTION_COOKIE_DOMAIN', 'PREPRODUCTION_SESSION_NAMESPACE', 'PRODUCTION_SESSION_NAMESPACE',
  'STORAGE_PROVIDER', 'CORS_ALLOWED_ORIGINS', 'CORS_ALLOW_CREDENTIALS',
  'PREPRODUCTION_SECRET_SOURCE', ...SECRET_REFERENCES,
  'PREPRODUCTION_MIGRATION_TARGET', 'MIGRATION_RUN_ON_STARTUP',
  'PREPRODUCTION_BACKUP_TARGET', 'PREPRODUCTION_RESTORE_TARGET',
  'PREPRODUCTION_RESTORE_ENABLED', 'PRODUCTION_RESTORE_ENABLED',
  'PREPRODUCTION_COMPOSE_PROJECT_NAME', ...L0_DISABLED_FLAGS,
];

// Only the deployment keys listed here have aliases. In particular, never
// treat PREPRODUCTION_* secret values as references or copy them into reports.
const ALIASED_KEYS = [
  ...REQUIRED_KEYS.filter(key => /^(PLATFORM|PREPRODUCTION|PRODUCTION)_/.test(key)),
  ...APPLICATION_IMAGES.flatMap(([, current, previous]) => [current, previous]),
  'PREPRODUCTION_ADMIN_BIND_PORT', 'PREPRODUCTION_BACKUP_DIR', 'PREPRODUCTION_RESTORE_DATABASE_NAME',
  'PREPRODUCTION_ROLLBACK_MIGRATION_COMPATIBLE',
  'PLATFORM_LOCAL_CREDENTIAL_KEY', 'PLATFORM_LOCAL_CREDENTIAL_KEY_REF', 'PLATFORM_DOUYIN_API_BASE_URL',
  'PLATFORM_OAUTH_REDIRECT_ALLOWLIST', 'PLATFORM_OAUTH_STATE_TTL_SECONDS',
  'PLATFORM_PROVIDER_REQUEST_TIMEOUT_SECONDS', 'PLATFORM_PROVIDER_CONNECT_TIMEOUT_SECONDS',
  'PLATFORM_PROVIDER_RESPONSE_HEADER_TIMEOUT_SECONDS', 'PLATFORM_PROVIDER_MAX_RESPONSE_BYTES',
  'PLATFORM_PROVIDER_CONCURRENCY', 'PLATFORM_SKU_PAGE_SIZE', 'PLATFORM_PAGINATION_LIMIT',
];

function legacyName(key) {
  if (key === 'PLATFORM_CAPABILITY_LEVEL') return 'P10_CURRENT_ALLOWED_LEVEL';
  if (key === 'PLATFORM_REAL_NETWORK_ENABLED') return 'P10_REAL_PLATFORM_NETWORK_ENABLED';
  if (key === 'PREPRODUCTION_RESTORE_ENABLED' || key === 'PREPRODUCTION_BACKUP_DIR') return `P10_${key}`;
  return `P10_${key.replace(/^(PLATFORM|PREPRODUCTION)_/, '')}`;
}

function resolveAliases(input, platformOnly = false) {
  const env = { ...input };
  const conflicts = [];
  for (const key of ALIASED_KEYS) {
    if (platformOnly && !key.startsWith('PLATFORM_')) continue;
    const legacy = legacyName(key);
    const old = value(input, legacy);
    if (!old) continue;
    if (value(input, key) && value(input, key) !== old) conflicts.push(key);
    else env[key] = old;
  }
  return { env, conflicts };
}

function value(env, key) { return String(env?.[key] ?? '').trim(); }
function hasKeys(env, keys) { return keys.every((key) => Object.hasOwn(env, key)); }
function isFalse(env, key) { return value(env, key).toLowerCase() === 'false'; }
function distinct(values) { return values.every((item, index) => item && values.indexOf(item) === index); }
function immutableApplicationImages(refs) {
  return distinct(refs) && refs.every((ref) => DIGEST_REFERENCE.test(ref));
}
function isL0(env) {
  return value(env, 'PLATFORM_CAPABILITY_LEVEL') === 'L0'
    && L0_DISABLED_FLAGS.every((key) => isFalse(env, key))
    && value(env, 'PLATFORM_LOCAL_CREDENTIAL_KEY') === ''
    && value(env, 'EXTERNAL_PROVIDER_MODE') === 'mock'
    && value(env, 'INVENTORY_SYNC_PROVIDER_MODE') === 'fixture';
}
function isHTTPS(raw) {
  try { return new URL(raw).protocol === 'https:'; } catch { return false; }
}
function normalizedCookieDomain(raw) {
  return value({ raw }, 'raw').toLowerCase().replace(/^\./, '');
}
function cookieDomainsAreIsolated(left, right) {
  const first = normalizedCookieDomain(left);
  const second = normalizedCookieDomain(right);
  return first && second && first !== second
    && !first.endsWith(`.${second}`) && !second.endsWith(`.${first}`);
}
function isExternalSecretReference(raw) {
  return /^(?:external|docker-secret|managed):\/\/[a-z0-9][a-z0-9/_.-]*$/i.test(String(raw).trim());
}

export function parseEnvText(raw = '') {
  const env = {};
  for (const sourceLine of String(raw).split(/\r?\n/)) {
    const line = sourceLine.trim();
    if (!line || line.startsWith('#')) continue;
    const index = line.indexOf('=');
    if (index < 1) continue;
    const key = line.slice(0, index).trim();
    let item = line.slice(index + 1).trim();
    if ((item.startsWith('"') && item.endsWith('"')) || (item.startsWith("'") && item.endsWith("'"))) {
      item = item.slice(1, -1);
    }
    env[key] = item;
  }
  return env;
}

export function readEnvFile(filePath) {
  return parseEnvText(fs.readFileSync(filePath, 'utf8'));
}

// Documentation supplies the inventory of deployment-only keys. Startup and
// L0 defaults must come from the template, and preflight uses the target env.
export function validateCanonicalTemplate(template = {}, stagingExample = '', deploymentExample = '') {
  const raw = typeof template === 'string' ? template : '';
  const env = typeof template === 'string' ? parseEnvText(raw) : template;
  const staging = parseEnvText(stagingExample);
  const deployment = parseEnvText(deploymentExample);
  const declared = { ...deployment, ...staging, ...env };
  const databaseKeys = [
    'DB_DRIVER', 'DB_HOST', 'DB_PORT', 'DB_USER', 'DB_PASSWORD', 'DB_NAME',
    'POSTGRES_DB', 'POSTGRES_USER', 'POSTGRES_PASSWORD',
    'PREPRODUCTION_DATABASE_PURPOSE', 'PREPRODUCTION_DATABASE_ID', 'PRODUCTION_DATABASE_ID', 'PREPRODUCTION_TEST_DATABASE_ID',
  ];
  const redisKeys = [
    'REDIS_ADDR', 'REDIS_PASSWORD', 'REDIS_DB',
    'PREPRODUCTION_REDIS_PURPOSE', 'PREPRODUCTION_REDIS_ID', 'PRODUCTION_REDIS_ID', 'PREPRODUCTION_TEST_REDIS_ID',
  ];
  const sessionKeys = [
    'AUTH_SESSION_MODE', 'AUTH_SECURE_COOKIE', 'AUTH_COOKIE_DOMAIN',
    'PRODUCTION_COOKIE_DOMAIN', 'PREPRODUCTION_SESSION_NAMESPACE', 'PRODUCTION_SESSION_NAMESPACE',
  ];
  const checks = [
    ['deploymentSeparation', !/^(?:# )?(?:P10|PREPRODUCTION|PRODUCTION)_/m.test(raw)
      && Object.keys(deployment).every(key => !/^(P10|PREPRODUCTION|PRODUCTION)_/.test(key) && !Object.hasOwn(env, key))
      && Object.keys(staging).every(key => /^(PREPRODUCTION|PRODUCTION)_/.test(key))],
    ['requiredConfiguration', hasKeys(declared, REQUIRED_KEYS)
      && hasKeys(env, [
        'APP_ENV', 'ADMIN_BOOTSTRAP_EMAIL', 'ADMIN_BOOTSTRAP_PHONE', 'ADMIN_BOOTSTRAP_PASSWORD',
        'APP_MASTER_KEY', 'JWT_SECRET', 'PAGINATION_CURSOR_SIGNING_KEY', 'COLLECTOR_SERVICE_TOKEN',
        'DB_DRIVER', 'DB_USER', 'DB_NAME', 'DB_PASSWORD', 'REDIS_PASSWORD', 'MIGRATION_RUN_ON_STARTUP',
        'METRICS_INTERNAL_ONLY', 'HTTP_TRUSTED_PROXY_CIDRS', 'METRICS_ALLOWLIST_CIDRS',
      ])],
    ['environmentKnown', ENVIRONMENT_PROFILES.includes(value(env, 'APP_ENV').toLowerCase())],
    ['preproductionEnvironmentMapping', PREPRODUCTION_APP_ENV === 'staging'
      && hasKeys(declared, ['PREPRODUCTION_ENVIRONMENT_PURPOSE', 'PREPRODUCTION_DEPLOYMENT_ID', 'PREPRODUCTION_COMPOSE_PROJECT_NAME'])],
    ['deploymentIdentity', hasKeys(declared, ['PREPRODUCTION_DEPLOYMENT_ID', 'PREPRODUCTION_COMPOSE_PROJECT_NAME'])],
    ['publicEndpointIsolation', hasKeys(declared, [
      'ADMIN_PUBLIC_URL', 'API_PUBLIC_URL', 'PRODUCTION_ADMIN_PUBLIC_URL', 'PRODUCTION_API_PUBLIC_URL',
    ])],
    ['databaseIsolation', hasKeys(declared, databaseKeys)],
    ['redisIsolation', hasKeys(declared, redisKeys)],
    ['secretExternalization', hasKeys(declared, ['PREPRODUCTION_SECRET_SOURCE', ...SECRET_REFERENCES])
      && value(deployment, 'POSTGRES_PASSWORD') === ''
      && ['ADMIN_BOOTSTRAP_PASSWORD', 'APP_MASTER_KEY', 'PAGINATION_CURSOR_SIGNING_KEY',
        'REDIS_PASSWORD', 'COLLECTOR_SERVICE_TOKEN'].every(key => value(env, key) === '')
      && value(env, 'PLATFORM_LOCAL_CREDENTIAL_KEY') === ''
      && value(env, 'TEST_DATABASE_URL') === ''
      && value(env, 'TEST_REDIS_URL') === ''],
    ['sessionIsolation', hasKeys(declared, sessionKeys)],
    ['stagingRuntimeSafety', hasKeys(declared, [
      'STORAGE_PROVIDER', 'CORS_ALLOWED_ORIGINS', 'CORS_ALLOW_CREDENTIALS',
      'ENABLE_SWAGGER', 'ENABLE_DEV_ROUTES', 'ENABLE_DEMO_SEED', 'ENABLE_DEBUG_ENDPOINTS',
    ])],
    ['capabilityDefaults', isL0(env)],
    ['applicationImages', hasKeys(declared, APPLICATION_IMAGES.map(([, current]) => current))],
    ['migrationSafety', hasKeys(declared, ['PREPRODUCTION_MIGRATION_TARGET', 'MIGRATION_RUN_ON_STARTUP'])],
    ['backupRestoreSafety', hasKeys(declared, [
      'PREPRODUCTION_BACKUP_TARGET', 'PREPRODUCTION_RESTORE_TARGET', 'PREPRODUCTION_RESTORE_ENABLED', 'PRODUCTION_RESTORE_ENABLED',
    ]) && isFalse(staging, 'PRODUCTION_RESTORE_ENABLED') && isFalse(staging, 'PREPRODUCTION_RESTORE_ENABLED')],
    ['rollbackFoundation', hasKeys(declared, [
      ...APPLICATION_IMAGES.map(([, , previous]) => previous), 'PREPRODUCTION_ROLLBACK_MIGRATION_COMPATIBLE',
    ])],
  ];
  const failed = checks.filter(([, passed]) => !passed).map(([id]) => id);
  return {
    status: failed.length === 0 ? 'passed' : 'failed',
    failed,
    failedCount: failed.length,
    environmentModel: {
      development: 'development', test: 'test', preproduction: 'staging', production: 'production',
    },
    currentAllowedLevel: 'L0',
    checks: checks.map(([id, passed]) => ({ id, status: passed ? 'passed' : 'failed' })),
  };
}

export function validatePreproductionContract(input = {}, mode = 'startup') {
  const { env, conflicts } = resolveAliases(input);
  const appEnv = value(env, 'APP_ENV').toLowerCase();
  const adminURL = value(env, 'ADMIN_PUBLIC_URL');
  const apiURL = value(env, 'API_PUBLIC_URL');
  const productionAdminURL = value(env, 'PRODUCTION_ADMIN_PUBLIC_URL');
  const productionAPIURL = value(env, 'PRODUCTION_API_PUBLIC_URL');
  const checks = [
    ['unambiguousEnvironment', conflicts.length === 0],
    ['requiredConfiguration', REQUIRED_KEYS.every((key) => value(env, key).length > 0)],
    ['environmentKnown', ENVIRONMENT_PROFILES.includes(appEnv)],
    ['preproductionEnvironmentMapping', appEnv === PREPRODUCTION_APP_ENV
      && value(env, 'PREPRODUCTION_ENVIRONMENT_PURPOSE') === 'preproduction'],
    ['deploymentIdentity', value(env, 'PREPRODUCTION_DEPLOYMENT_ID').startsWith('trademind-preproduction-')
      && value(env, 'PREPRODUCTION_COMPOSE_PROJECT_NAME') === 'trademind-preproduction'],
    ['publicEndpointIsolation', isHTTPS(adminURL) && isHTTPS(apiURL)
      && isHTTPS(productionAdminURL) && isHTTPS(productionAPIURL)
      && adminURL !== productionAdminURL && apiURL !== productionAPIURL],
    ['databaseIsolation', value(env, 'DB_DRIVER') === 'postgres'
      && value(env, 'PREPRODUCTION_DATABASE_PURPOSE') === 'preproduction'
      && /(?:preproduction|staging)/i.test(value(env, 'DB_NAME'))
      && distinct([value(env, 'PREPRODUCTION_DATABASE_ID'), value(env, 'PRODUCTION_DATABASE_ID'), value(env, 'PREPRODUCTION_TEST_DATABASE_ID')])],
    ['redisIsolation', value(env, 'PREPRODUCTION_REDIS_PURPOSE') === 'preproduction'
      && distinct([value(env, 'PREPRODUCTION_REDIS_ID'), value(env, 'PRODUCTION_REDIS_ID'), value(env, 'PREPRODUCTION_TEST_REDIS_ID')])],
    ['secretExternalization', ['external', 'docker_secret', 'managed'].includes(value(env, 'PREPRODUCTION_SECRET_SOURCE'))
      && SECRET_REFERENCES.every((key) => isExternalSecretReference(value(env, key)))
      && ['APP_MASTER_KEY', 'JWT_SECRET', 'DB_PASSWORD', 'REDIS_PASSWORD', 'COLLECTOR_SERVICE_TOKEN']
        .every((key) => value(env, key).length === 0)],
    ['sessionIsolation', value(env, 'AUTH_SESSION_MODE') === 'secure_session'
      && value(env, 'AUTH_SECURE_COOKIE').toLowerCase() === 'true'
      && cookieDomainsAreIsolated(value(env, 'AUTH_COOKIE_DOMAIN'), value(env, 'PRODUCTION_COOKIE_DOMAIN'))
      && value(env, 'PREPRODUCTION_SESSION_NAMESPACE') !== value(env, 'PRODUCTION_SESSION_NAMESPACE')],
    ['stagingRuntimeSafety', ['cos', 'oss', 's3', 'r2', 'minio'].includes(value(env, 'STORAGE_PROVIDER').toLowerCase())
      && value(env, 'CORS_ALLOWED_ORIGINS') === adminURL
      && value(env, 'CORS_ALLOW_CREDENTIALS').toLowerCase() === 'true'
      && ['ENABLE_SWAGGER', 'ENABLE_DEV_ROUTES', 'ENABLE_DEMO_SEED', 'ENABLE_DEBUG_ENDPOINTS']
        .every((key) => isFalse(env, key))],
    ['capabilityDefaults', isL0(env)],
    ['applicationImages', mode === 'rollback' || immutableApplicationImages(APPLICATION_IMAGES.map(([, current]) => value(env, current)))],
    ['migrationSafety', value(env, 'PREPRODUCTION_MIGRATION_TARGET') === 'preproduction'
      && value(env, 'MIGRATION_RUN_ON_STARTUP').toLowerCase() === 'true'],
    ['backupRestoreSafety', value(env, 'PREPRODUCTION_BACKUP_TARGET') === 'preproduction'
      && value(env, 'PREPRODUCTION_RESTORE_TARGET') === 'preproduction_restore'
      && value(env, 'PREPRODUCTION_RESTORE_ENABLED').toLowerCase() === 'true'
      && isFalse(env, 'PRODUCTION_RESTORE_ENABLED')],
    ['rollbackFoundation', mode !== 'rollback' || (
      immutableApplicationImages(APPLICATION_IMAGES.map(([, , previous]) => value(env, previous)))
      && value(env, 'PREPRODUCTION_ROLLBACK_MIGRATION_COMPATIBLE').toLowerCase() === 'true'
    )],
  ];
  const failed = checks.filter(([, passed]) => !passed).map(([id]) => id);
  return {
    status: failed.length === 0 ? 'passed' : 'failed',
    failed,
    conflicts,
    failedCount: failed.length,
    environmentModel: {
      development: 'development', test: 'test', preproduction: 'staging', production: 'production',
    },
    currentAllowedLevel: 'L0',
    checks: checks.map(([id, passed]) => ({ id, status: passed ? 'passed' : 'failed' })),
  };
}

// Check the values Docker Compose will actually pass to the processes. Exported
// shell variables can differ from the env_file included in a service.
export function validatePreproductionCompose(compose, input) {
  const { env, conflicts } = resolveAliases(input);
  const services = compose?.services ?? {};
  const { env: backend, conflicts: runtimeConflicts } = resolveAliases(services.backend?.environment ?? {}, true);
  const collector = services.collector?.environment ?? {};
  const images = APPLICATION_IMAGES.map(([service]) => value(services[service], 'image'));
  const expected = APPLICATION_IMAGES.map(([, current]) => value(env, current));
  const token = collector.COLLECTOR_SERVICE_TOKEN;
  const checks = [
    ['unambiguousComposeInputs', conflicts.length === 0],
    ['resolvedApplicationImages', immutableApplicationImages(images) && images.every((ref, index) => ref === expected[index])],
    ['resolvedRuntimeProfile', runtimeConflicts.length === 0 && value(backend, 'APP_ENV') === PREPRODUCTION_APP_ENV && isL0(backend)],
    ['resolvedCollectorConnection', value(backend, 'COLLECTOR_BASE_URL') === 'http://collector:3001'
      && typeof token === 'string' && /^[\x21-\x7e]{32,}$/u.test(token) && token === backend.COLLECTOR_SERVICE_TOKEN],
  ];
  return { images, failed: checks.filter(([, passed]) => !passed).map(([id]) => id) };
}

export function validateExternalInfrastructureEvidence(evidence = {}) {
  const checks = [
    ['status', evidence.externalInfrastructureStatus === 'provisioned'],
    ['host', evidence.preproductionHostAvailable === true],
    ['database', evidence.preproductionDatabaseProvisioned === true && evidence.databaseIsolationProven === true],
    ['redis', evidence.preproductionRedisProvisioned === true && evidence.redisIsolationProven === true],
    ['domain', evidence.preproductionDomainProvisioned === true],
    ['deploymentCredential', evidence.deploymentCredentialAvailable === true],
    ['deploymentRehearsal', evidence.deploymentRehearsed === true],
    ['teardownRehearsal', evidence.teardownRehearsed === true],
  ];
  const failed = checks.filter(([, passed]) => !passed).map(([id]) => id);
  return { status: failed.length === 0 ? 'passed' : 'failed', failed, failedCount: failed.length };
}
