import { createHash } from 'node:crypto';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { describe, expect, it, onTestFinished } from 'vitest';
import { verifyOciImage } from '../../scripts/release/verify-oci-image.mjs';

const revision = 'a'.repeat(40);
const repository = 'owner/trademind-ai';
const version = '1.2.3';

function createLayout(service: string) {
  const layout = mkdtempSync(join(tmpdir(), 'trademind-oci-'));
  onTestFinished(() => rmSync(layout, { recursive: true, force: true }));
  const blobs = join(layout, 'blobs', 'sha256');
  mkdirSync(blobs, { recursive: true });
  writeFileSync(join(layout, 'oci-layout'), JSON.stringify({ imageLayoutVersion: '1.0.0' }));
  function blob(value: unknown) {
    const body = JSON.stringify(value);
    const hex = createHash('sha256').update(body).digest('hex');
    writeFileSync(join(blobs, hex), body);
    return { digest: `sha256:${hex}`, size: Buffer.byteLength(body) };
  }
  const configSource = {
    uri: `https://github.com/${repository}.git#${revision}${service === 'backend' ? ':backend' : ''}`,
    path: service === 'backend' ? 'Dockerfile' : `${service}/Dockerfile`,
    digest: { sha1: revision },
  };
  const layer = blob('layer');
  const digests: Record<string, string> = {};
  const manifests = ['arm64', 'amd64'].flatMap((architecture) => {
    const platform = { os: 'linux', architecture };
    const config = blob({
      ...platform,
      config: { Labels: {
        'org.opencontainers.image.title': `TradeMind ${service[0].toUpperCase()}${service.slice(1)}`,
        'org.opencontainers.image.revision': revision,
        'org.opencontainers.image.version': version,
      } },
    });
    const image = blob({ config, layers: [layer] });
    digests[`linux/${architecture}`] = image.digest;
    function statement(predicateType: string, predicate: object) {
      return {
        ...blob({
          _type: 'https://in-toto.io/Statement/v1', predicateType, predicate,
          subject: [{ digest: { sha256: image.digest.slice(7) } }],
        }),
        mediaType: 'application/vnd.in-toto+json',
        annotations: { 'in-toto.io/predicate-type': predicateType },
      };
    }
    const attached = blob({
      artifactType: 'application/vnd.docker.attestation.manifest.v1+json',
      config: blob({}), subject: image,
      layers: [
        statement('https://spdx.dev/Document', { spdxVersion: 'SPDX-2.3', SPDXID: 'SPDXRef-DOCUMENT' }),
        statement('https://slsa.dev/provenance/v1', { buildDefinition: { externalParameters: { configSource } } }),
      ],
    });
    return [
      { ...image, platform },
      { ...attached, annotations: { 'vnd.docker.reference.type': 'attestation-manifest', 'vnd.docker.reference.digest': image.digest } },
    ];
  });
  const index = { ...blob({ manifests }), mediaType: 'application/vnd.oci.image.index.v1+json' };
  writeFileSync(join(layout, 'index.json'), JSON.stringify({ manifests: [index] }));
  return { layout, index, layer: join(blobs, layer.digest.slice(7)), digests };
}

describe('release OCI artifacts', () => {
  it.each(['backend', 'admin', 'collector'])('pins both %s child digests independent of index order', async (service) => {
    const { layout, index, digests } = createLayout(service);
    await expect(verifyOciImage(layout, index.digest, service, version, revision, repository)).resolves.toEqual(digests);
  });

  it('rejects substituted release inputs and corrupted content before publication', async () => {
    const { layout, index, layer } = createLayout('admin');
    const { digest } = index;
    await expect(verifyOciImage(layout, `sha256:${'0'.repeat(64)}`, 'admin', version, revision, repository)).rejects.toThrow(/index digest/u);
    await expect(verifyOciImage(layout, digest, 'collector', version, revision, repository)).rejects.toThrow(/service mismatch/u);
    await expect(verifyOciImage(layout, digest, 'admin', '1.2.4', revision, repository)).rejects.toThrow(/version mismatch/u);
    await expect(verifyOciImage(layout, digest, 'admin', version, 'b'.repeat(40), repository)).rejects.toThrow(/revision mismatch/u);
    await expect(verifyOciImage(layout, digest, 'admin', version, revision, 'other/repo')).rejects.toThrow(/provenance source/u);
    writeFileSync(layer, JSON.stringify('other'));
    await expect(verifyOciImage(layout, digest, 'admin', version, revision, repository)).rejects.toThrow(/layer digest mismatch/u);
  });
});
