import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { createReadStream, lstatSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { validateStatementDescriptors, verifyPlatformAttestations } from './verify-image-attestations.mjs';

const digestPattern = /^sha256:[0-9a-f]{64}$/u;
const architectures = ['amd64', 'arm64'];
const metadataLimit = 16 * 1024 * 1024;

function blobPath(layout, { digest, size }) {
  assert(typeof digest === 'string' && digestPattern.test(digest), 'Invalid OCI digest');
  const path = join(layout, 'blobs', 'sha256', digest.slice(7));
  const file = lstatSync(path);
  assert(file.isFile() && Number.isSafeInteger(size) && size > 0 && file.size === size, 'Invalid OCI blob size');
  return path;
}

function readLayoutFile(layout, name) {
  const path = join(layout, name);
  const file = lstatSync(path);
  assert(file.isFile() && file.size <= metadataLimit, `Invalid OCI layout file: ${name}`);
  return JSON.parse(readFileSync(path, 'utf8'));
}

function readMetadata(layout, descriptor, limit = metadataLimit) {
  assert(descriptor?.size <= limit, 'Missing or oversized OCI metadata');
  const body = readFileSync(blobPath(layout, descriptor));
  assert(`sha256:${createHash('sha256').update(body).digest('hex')}` === descriptor.digest, 'OCI metadata digest mismatch');
  return JSON.parse(body.toString('utf8'));
}

async function verifyLayer(layout, descriptor) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(blobPath(layout, descriptor))) hash.update(chunk);
  assert(`sha256:${hash.digest('hex')}` === descriptor.digest, 'OCI layer digest mismatch');
}

// Check the same content-addressed graph before scanning and after artifact transfer.
// Never trust a tag, the order of entries in index.json, or the artifact name alone.
export async function verifyOciImage(layout, digest, service, version, revision, repository) {
  assert(['backend', 'admin', 'collector'].includes(service), 'Unknown release service');
  assert(digestPattern.test(digest), 'Invalid OCI index digest');
  assert(readLayoutFile(layout, 'oci-layout').imageLayoutVersion === '1.0.0', 'Unsupported OCI layout version');
  const root = readLayoutFile(layout, 'index.json');
  const descriptor = root.manifests?.find((entry) => entry.digest === digest);
  assert(descriptor?.mediaType === 'application/vnd.oci.image.index.v1+json', 'Expected OCI index digest not found');
  const index = readMetadata(layout, descriptor);
  assert(index.manifests?.length === 4, 'Expected two Linux images and two attestation manifests');
  const title = `TradeMind ${service[0].toUpperCase()}${service.slice(1)}`;
  const platformDigests = {};
  const attestations = {};
  const layers = [];
  for (const arch of architectures) {
    const platform = `linux/${arch}`;
    const images = index.manifests.filter((item) => item.platform?.os === 'linux' && item.platform?.architecture === arch);
    assert(images.length === 1, `Expected exactly one ${platform} manifest`);
    const [image] = images;
    const manifest = readMetadata(layout, image);
    const config = readMetadata(layout, manifest.config);
    const labels = config.config?.Labels;
    assert(config.os === 'linux' && config.architecture === arch, `${platform} config platform mismatch`);
    assert(labels?.['org.opencontainers.image.title'] === title, `${platform} service mismatch`);
    assert(labels['org.opencontainers.image.revision'] === revision, `${platform} revision mismatch`);
    assert(labels['org.opencontainers.image.version'] === version, `${platform} version mismatch`);
    assert(Array.isArray(manifest.layers) && manifest.layers.length > 0, `${platform} image layers are missing`);
    for (const layer of manifest.layers) await verifyLayer(layout, layer);
    platformDigests[platform] = image.digest;

    const attached = index.manifests.filter((item) =>
      item.annotations?.['vnd.docker.reference.type'] === 'attestation-manifest'
      && item.annotations?.['vnd.docker.reference.digest'] === image.digest,
    );
    assert(attached.length === 1, `${platform} must have one attached attestation manifest`);
    const attestation = readMetadata(layout, attached[0]);
    readMetadata(layout, attestation.config);
    attestations[attached[0].digest] = attestation;
    layers.push(...attestation.layers);
  }
  const statements = {};
  for (const layer of validateStatementDescriptors(layers).values()) {
    statements[layer.digest] = readMetadata(layout, layer, layer.size);
  }
  verifyPlatformAttestations({
    index, attestations, statements, platformDigests,
    expectedRevision: revision,
    expectedRepository: repository,
    expectedSourceSubdir: service === 'backend' ? 'backend' : '.',
    expectedSourcePath: service === 'backend' ? 'Dockerfile' : `${service}/Dockerfile`,
  });
  return platformDigests;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === resolve(process.argv[1])) {
  try {
    const digests = await verifyOciImage(...process.argv.slice(2));
    for (const arch of architectures) console.log(`${arch}_digest=${digests[`linux/${arch}`]}`);
  } catch (error) {
    // JSON parser errors can include untrusted image or statement contents.
    const message = error instanceof SyntaxError ? 'Invalid OCI JSON' : error.message;
    console.error(`::error::OCI image verification failed: ${message}`);
    process.exitCode = 1;
  }
}
