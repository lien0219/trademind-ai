import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { parse } from 'yaml';
import {
  parseEnvText,
  validateCanonicalTemplate,
  validatePreproductionCompose,
  validatePreproductionContract,
} from '../../scripts/preproduction-contract.mjs';

const root = path.resolve(__dirname, '..', '..');
const read = (file: string) => readFileSync(path.join(root, file), 'utf8');
const reference = (digit: string) => `ghcr.io/lien0219/trademind@sha256:${digit.repeat(64)}`;

function documentedEnv(heading: string) {
  const section = read('docs/env.md').split(`## ${heading}`)[1].split('\n## ')[0];
  return section.split('```env')[1].split('```')[0];
}

function stagingEnv(): Record<string, string> {
  return {
    ...parseEnvText(read('.env.example')),
    ...parseEnvText(read('tests/workflow/fixtures/preproduction.env')),
  };
}

const previousImages = {
  PREPRODUCTION_PREVIOUS_API_IMAGE: reference('d'),
  PREPRODUCTION_PREVIOUS_ADMIN_IMAGE: reference('e'),
  PREPRODUCTION_PREVIOUS_COLLECTOR_IMAGE: reference('f'),
  PREPRODUCTION_ROLLBACK_MIGRATION_COMPATIBLE: 'true',
};

describe('independent preproduction deployment', () => {
  it('keeps infrastructure credentials out of the full Collector container', () => {
    const { services } = parse(read('docker-compose.full.yml'));
    expect(services.collector.env_file).toBeUndefined();
    expect(Object.keys(services.collector.environment).filter(key =>
      !key.startsWith('COLLECTOR_') && !['BROWSER_PROFILE_ROOT', 'NODE_ENV'].includes(key),
    )).toEqual([]);
    expect(services.backend.environment.COLLECTOR_SERVICE_TOKEN).toBe(services.collector.environment.COLLECTOR_SERVICE_TOKEN);
    expect(services.postgres.environment.POSTGRES_PASSWORD).toContain('${DB_PASSWORD:-');
  });

  it('keeps isolated test inputs out of deployment templates, including commented examples', () => {
    const { services } = parse(read('docker-compose.full.yml'));
    const templateKeys = Array.from(
      [read('.env.example'), documentedEnv('按需部署配置')].join('\n').matchAll(/^[ \t]*#?[ \t]*([A-Z][A-Z0-9_]*)[ \t]*=/gm),
      match => match[1],
    );
    const serviceKeys = Object.keys(services).flatMap(name => Object.keys(services[name].environment ?? {}));
    const deploymentKeys = [...templateKeys, ...serviceKeys];
    const testPrefixes = [
      'TEST_', 'ADMIN_E2E_', 'PERFORMANCE_', 'ALLOW_PERFORMANCE_DATASET',
      'P7_DIAGNOSTIC', 'P7_PERF_', 'P7V2_PERF_', 'P7V2_WEBHOOK_TEST_',
      'WEBHOOK_ENABLE_TEST_VERIFIER', 'DOUYIN_WEBHOOK_TEST_', 'ENABLE_DOUYIN_WEBHOOK_DEMO_FALLBACK',
    ];
    expect(deploymentKeys.filter(key => testPrefixes.some(prefix => key.startsWith(prefix)))).toEqual([]);
  });

  it('documents each startup key once and keeps deployment secrets out of the template', () => {
    const template = read('.env.example');
    const lines = template.split(/\r?\n/);
    const seen = new Set<string>();
    for (const [index, line] of lines.entries()) {
      const key = line.match(/^([A-Z][A-Z0-9_]*)=/)?.[1];
      if (!key) continue;
      expect(seen.has(key), key).toBe(false);
      seen.add(key);
      expect(lines[index - 1], key).toMatch(/^# \S/);
    }
    const staging = documentedEnv('独立预生产');
    const deployment = documentedEnv('按需部署配置');
    for (const key of ['ADMIN_BOOTSTRAP_EMAIL', 'ADMIN_BOOTSTRAP_PHONE', 'PAGINATION_CURSOR_SIGNING_KEY', 'JWT_SECRET']) {
      const reduced = lines.filter(line => !line.startsWith(key + '=')).join('\n');
      expect(validateCanonicalTemplate(reduced, staging, deployment).failed).toContain('requiredConfiguration');
    }
    const withSecret = template.replace('PAGINATION_CURSOR_SIGNING_KEY=', 'PAGINATION_CURSOR_SIGNING_KEY=example');
    expect(validateCanonicalTemplate(withSecret, staging, deployment).failed).toContain('secretExternalization');
  });

  it('lets local addresses inherit defaults while requiring explicit staging endpoints', () => {
    const defaults = parseEnvText(read('.env.example'));
    expect(defaults.DB_DRIVER).toBe('postgres');
    for (const key of ['ADMIN_PUBLIC_URL', 'API_PUBLIC_URL', 'DB_HOST', 'DB_PORT', 'REDIS_ADDR']) {
      expect(defaults).not.toHaveProperty(key);
    }
    const env = stagingEnv();
    for (const key of ['ADMIN_PUBLIC_URL', 'API_PUBLIC_URL']) {
      const result = validatePreproductionContract({ ...env, [key]: '' }, 'startup');
      expect(result.failed).toContain('publicEndpointIsolation');
    }
    expect(validatePreproductionContract({ ...env, DB_DRIVER: '' }, 'startup').failed).toContain('databaseIsolation');
  });

  it('separates deployment examples from startup defaults and explicit safety switches', () => {
    const template = read('.env.example');
    const staging = documentedEnv('独立预生产');
    const deployment = documentedEnv('按需部署配置');
    const check = (root = template, isolated = staging, options = deployment) =>
      validateCanonicalTemplate(root, isolated, options).failed;
    expect(check()).toEqual([]);
    expect(template).not.toMatch(/^(?:# )?(?:P10|PREPRODUCTION|PRODUCTION)_/m);
    expect(template).not.toMatch(/^[ \t]*#[ \t]*[A-Z][A-Z0-9_]*[ \t]*=/m);
    expect(check(template.replace('COLLECT_QUEUE_ENABLED=false', '# COLLECT_QUEUE_ENABLED=false'))).toContain('capabilityDefaults');
    expect(check(template, staging.replace('PREPRODUCTION_DEPLOYMENT_ID=', ''))).toContain('deploymentIdentity');
    expect(check(template, staging.replace(/^PRODUCTION_RESTORE_ENABLED=false/m, 'PRODUCTION_RESTORE_ENABLED=true'))).toContain('backupRestoreSafety');
    expect(check(template, staging, deployment.replace('API_PUBLIC_URL=', ''))).toContain('publicEndpointIsolation');
    expect(check(template, staging, deployment.replace('POSTGRES_PASSWORD=', 'POSTGRES_PASSWORD=example'))).toContain('secretExternalization');
  });

  it('accepts a first deployment and requires all three compatible images only for rollback', () => {
    const env = stagingEnv();
    expect(validatePreproductionContract(env, 'startup').failed).toEqual([]);
    expect(validatePreproductionContract(env, 'rollback').failed).toContain('rollbackFoundation');
    expect(validatePreproductionContract({ ...env, ...previousImages }, 'rollback').failed).toEqual([]);
    expect(validatePreproductionContract({ ...env, ...previousImages, PREPRODUCTION_PREVIOUS_COLLECTOR_IMAGE: '' }, 'rollback').failed).toContain('rollbackFoundation');
  });

  it('accepts legacy deployments and fails closed on mixed names or missing explicit guards', () => {
    const canonical = stagingEnv();
    const legacy = Object.fromEntries(Object.entries(canonical).map(([key, raw]) => {
      if (key === 'PLATFORM_CAPABILITY_LEVEL') return ['P10_CURRENT_ALLOWED_LEVEL', raw];
      if (key === 'PLATFORM_REAL_NETWORK_ENABLED') return ['P10_REAL_PLATFORM_NETWORK_ENABLED', raw];
      if (key === 'PREPRODUCTION_RESTORE_ENABLED' || key.startsWith('PRODUCTION_')) return [`P10_${key}`, raw];
      return [key.replace(/^(PLATFORM|PREPRODUCTION)_/, 'P10_'), raw];
    }));
    expect(validatePreproductionContract(legacy).failed).toEqual([]);
    expect(validatePreproductionContract({ ...legacy, ...canonical }).failed).toEqual([]);
    expect(validatePreproductionContract({ ...legacy, P10_REAL_PLATFORM_NETWORK_ENABLED: 'true' }).failed).toContain('capabilityDefaults');
    for (const conflict of [
      { P10_CURRENT_ALLOWED_LEVEL: 'L3' },
      { P10_REAL_PLATFORM_NETWORK_ENABLED: 'true' },
      { P10_DEPLOYMENT_ID: 'other' },
      { P10_PRODUCTION_RESTORE_ENABLED: 'true' },
      { P10_API_IMAGE: reference('f') },
    ]) {
      expect(validatePreproductionContract({ ...canonical, ...conflict }).failed).toContain('unambiguousEnvironment');
    }
    const conflict = validatePreproductionContract({
      ...canonical, PLATFORM_LOCAL_CREDENTIAL_KEY: 'sample-one', P10_LOCAL_CREDENTIAL_KEY: 'sample-two',
    });
    expect(conflict.conflicts).toEqual(['PLATFORM_LOCAL_CREDENTIAL_KEY']);
    expect(JSON.stringify(conflict)).not.toContain('sample-');
    expect(validatePreproductionContract({ ...canonical, PLATFORM_REAL_PROVIDER_ENABLED: '' }).failed).toContain('capabilityDefaults');
    expect(validatePreproductionContract({ ...canonical, PRODUCTION_RESTORE_ENABLED: '' }).failed).toContain('backupRestoreSafety');
    expect(validatePreproductionContract({ ...canonical, PREPRODUCTION_DEPLOYMENT_ID: '' }).failed).toContain('deploymentIdentity');
  });

  it('rejects missing, mutable or reused application images', () => {
    const env = stagingEnv();
    for (const image of ['', 'ghcr.io/lien0219/trademind:collector-main', env.PREPRODUCTION_ADMIN_IMAGE]) {
      expect(validatePreproductionContract({ ...env, PREPRODUCTION_COLLECTOR_IMAGE: image }, 'startup').failed).toContain('applicationImages');
    }
    expect(validatePreproductionContract({ ...env, ...previousImages, PREPRODUCTION_PREVIOUS_COLLECTOR_IMAGE: previousImages.PREPRODUCTION_PREVIOUS_ADMIN_IMAGE }, 'rollback').failed).toContain('rollbackFoundation');
  });

  it('rejects platform promotion and credentials reused from another deployment', () => {
    const env = stagingEnv();
    for (const unsafe of [
      { PLATFORM_CAPABILITY_LEVEL: 'L1' },
      { PLATFORM_REAL_NETWORK_ENABLED: 'true' },
      { PLATFORM_REAL_PRODUCT_DRAFT_WRITE_ENABLED: 'true' },
      { COLLECT_QUEUE_ENABLED: 'true' },
    ]) {
      expect(validatePreproductionContract({ ...env, ...unsafe }, 'startup').failed).toContain('capabilityDefaults');
    }
    expect(validatePreproductionContract({ ...env, COLLECTOR_SERVICE_TOKEN: 'a'.repeat(32) }, 'startup').failed).toContain('secretExternalization');
    expect(validatePreproductionContract({ ...env, PREPRODUCTION_COLLECTOR_SERVICE_TOKEN_REF: '' }, 'startup').failed).toContain('secretExternalization');
  });

  it('checks the service environment Compose will inject after interpolation', () => {
    const env = stagingEnv();
    const token = 'preproduction-test-token-'.repeat(2);
    const backendEnv: Record<string, string> = {
      ...env, COLLECTOR_BASE_URL: 'http://collector:3001', COLLECTOR_SERVICE_TOKEN: token,
    };
    const compose = { services: {
      backend: { image: env.PREPRODUCTION_API_IMAGE, environment: backendEnv },
      admin: { image: env.PREPRODUCTION_ADMIN_IMAGE },
      collector: { image: env.PREPRODUCTION_COLLECTOR_IMAGE, environment: { COLLECTOR_SERVICE_TOKEN: token } },
    } };
    expect(validatePreproductionCompose(compose, env).failed).toEqual([]);
    const mixed = { ...compose.services.backend, environment: {
      ...compose.services.backend.environment, P10_REAL_PLATFORM_NETWORK_ENABLED: 'true',
    } };
    expect(validatePreproductionCompose({ services: { ...compose.services, backend: mixed } }, env).failed).toContain('resolvedRuntimeProfile');
    backendEnv.PLATFORM_CAPABILITY_LEVEL = 'L3';
    expect(validatePreproductionCompose(compose, env).failed).toContain('resolvedRuntimeProfile');
    backendEnv.PLATFORM_CAPABILITY_LEVEL = 'L0';
    backendEnv.COLLECTOR_SERVICE_TOKEN = 'mismatch';
    expect(validatePreproductionCompose(compose, env).failed).toContain('resolvedCollectorConnection');
    compose.services.collector.image = env.PREPRODUCTION_ADMIN_IMAGE;
    expect(validatePreproductionCompose(compose, env).failed).toContain('resolvedApplicationImages');
  });

  it('gives Collector an isolated service and matched backend credentials', () => {
    const { services, networks, volumes } = parse(read('deploy/preproduction/compose.yml'));
    expect(Object.keys(services).sort()).toEqual(['admin', 'backend', 'collector', 'postgres', 'redis']);
    expect(networks.preproduction.internal).toBe(true);
    expect(services.collector.image).toMatch(/^\$\{PREPRODUCTION_COLLECTOR_IMAGE:-\$\{P10_COLLECTOR_IMAGE:\?/u);
    expect(services.collector.networks).toEqual(['preproduction']);
    expect(services.collector).not.toHaveProperty('ports');
    expect(services.collector).not.toHaveProperty('env_file');
    expect(services.collector.environment.COLLECTOR_SERVICE_TOKEN).toMatch(/^\$\{PREPRODUCTION_COLLECTOR_SERVICE_TOKEN:\?/u);
    expect(services.collector.environment.COLLECTOR_SERVICE_TOKEN).toBe(services.backend.environment.COLLECTOR_SERVICE_TOKEN);
    expect(services.backend.environment.COLLECTOR_BASE_URL).toBe('http://collector:3001');
    expect(services.backend.depends_on.collector.condition).toBe('service_healthy');
    expect(services.admin.healthcheck.test).toContain('http://127.0.0.1/');
    expect(volumes.preproduction_collector_profiles.name).toBe('trademind-preproduction-collector-profiles');
    expect(volumes.preproduction_collector_storage_states.name).toBe('trademind-preproduction-collector-storage-states');
  });

  it('wires migrations to the same database identity as the isolated PostgreSQL service', () => {
    const { services } = parse(read('deploy/preproduction/compose.yml'));
    expect(services.backend.environment.DB_DRIVER).toBe('postgres');
    expect(services.backend.environment.DB_NAME).toBe(services.postgres.environment.POSTGRES_DB);
    expect(services.backend.environment.DB_USER).toBe(services.postgres.environment.POSTGRES_USER);
  });

  it('publishes the Admin proxy on host loopback while API and Collector stay on the internal bridge', () => {
    const { services, networks } = parse(read('deploy/preproduction/compose.yml'));
    expect(networks.admin_ingress.name).toBe('trademind-preproduction-ingress');
    expect(services.admin.networks).toEqual(['preproduction', 'admin_ingress']);
    expect(services.admin.ports).toEqual(['127.0.0.1:${PREPRODUCTION_ADMIN_BIND_PORT:-${P10_ADMIN_BIND_PORT:-18000}}:80']);
    for (const service of [services.backend, services.postgres, services.redis, services.collector]) {
      expect(service.networks).toEqual(['preproduction']);
      expect(service).not.toHaveProperty('ports');
    }
  });

  it('deploys and rolls back the three image set with container-network probes', () => {
    const deploy = read('deploy/scripts/deploy-preproduction.sh');
    const rollback = read('deploy/scripts/rollback-preproduction.sh');
    const readiness = read('deploy/scripts/check-preproduction-readiness.sh');
    expect(deploy).toContain('--dry-run');
    expect(deploy).toContain('pull backend admin collector');
    expect(deploy).toContain('up -d --wait');
    expect(rollback).toContain('PREPRODUCTION_COLLECTOR_IMAGE="${PREPRODUCTION_PREVIOUS_COLLECTOR_IMAGE:-$P10_PREVIOUS_COLLECTOR_IMAGE}"');
    expect(rollback).toContain('bash "$ROOT/deploy/scripts/deploy-preproduction.sh"');
    expect(readiness).toContain('exec -T admin');
    expect(readiness).toContain('exec -T backend');
    expect(readiness).toContain('/api/v1/health');
    expect(readiness).toContain('/v1/providers');
  });
});
