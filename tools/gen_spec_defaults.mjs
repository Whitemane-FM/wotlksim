// Generates sim/web/specdefaults.json from the UI spec configurations.
//
// Loads each ui/<dir>/sim.ts through Vite SSR with browser globals stubbed,
// reads the registered IndividualSimUIConfig via getSpecConfig(spec), and
// serializes the defaults using the protobuf-ts static toJson functions so
// the output matches protojson field names consumed by Go.
//
// Run from the repository root: node tools/gen_spec_defaults.mjs

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '..');
const uiRoot = path.join(repoRoot, 'ui');
const outFile = path.join(repoRoot, 'sim', 'web', 'specdefaults.json');

const noop = () => {};

function makeElementStub(tag = 'div') {
	const element = {
		tagName: String(tag).toUpperCase(),
		nodeName: String(tag).toUpperCase(),
		style: { setProperty: noop, removeProperty: noop, getPropertyValue: () => '' },
		classList: {
			add: noop,
			remove: noop,
			toggle: noop,
			contains: () => false,
		},
		dataset: {},
		attributes: {},
		children: [],
		childNodes: [],
		parentElement: null,
		parentNode: null,
		ownerDocument: null,
		innerHTML: '',
		outerHTML: '',
		textContent: '',
		innerText: '',
		value: '',
		checked: false,
		disabled: false,
		hidden: false,
		scrollTop: 0,
		scrollLeft: 0,
		clientWidth: 0,
		clientHeight: 0,
		offsetWidth: 0,
		offsetHeight: 0,
		appendChild: child => child,
		append: noop,
		prepend: noop,
		insertBefore: child => child,
		removeChild: child => child,
		remove: noop,
		replaceChildren: noop,
		addEventListener: noop,
		removeEventListener: noop,
		dispatchEvent: () => true,
		setAttribute: noop,
		getAttribute: () => null,
		hasAttribute: () => false,
		removeAttribute: noop,
		querySelector: () => null,
		querySelectorAll: () => [],
		getElementsByTagName: () => [],
		getElementsByClassName: () => [],
		getBoundingClientRect: () => ({ x: 0, y: 0, top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0 }),
		focus: noop,
		blur: noop,
		click: noop,
		contains: () => false,
		closest: () => null,
		matches: () => false,
		scrollIntoView: noop,
		getContext: () => ({
			canvas: element,
			fillRect: noop,
			clearRect: noop,
			measureText: () => ({ width: 0 }),
			save: noop,
			restore: noop,
			translate: noop,
			scale: noop,
			beginPath: noop,
			closePath: noop,
			moveTo: noop,
			lineTo: noop,
			stroke: noop,
			fill: noop,
			arc: noop,
			createLinearGradient: () => ({ addColorStop: noop }),
		}),
		toDataURL: () => '',
	};
	return element;
}

function defineGlobal(name, value) {
	try {
		globalThis[name] = value;
	} catch {
		// Some Node versions expose read-only globals (e.g. navigator).
	}
	if (globalThis[name] !== value) {
		Object.defineProperty(globalThis, name, {
			value,
			configurable: true,
			writable: true,
		});
	}
}

function makeStorage() {
	const store = new Map();
	return {
		get length() {
			return store.size;
		},
		key(i) {
			return Array.from(store.keys())[i] ?? null;
		},
		getItem(key) {
			const k = String(key);
			return store.has(k) ? store.get(k) : null;
		},
		setItem(key, value) {
			store.set(String(key), String(value));
		},
		removeItem(key) {
			store.delete(String(key));
		},
		clear() {
			store.clear();
		},
	};
}

function installFetchStub() {
	const originalFetch = globalThis.fetch;
	const dbPrefix = '/wotlksim/assets/database/';
	const loadLocalDb = url => {
		const normalized = String(url);
		if (!normalized.startsWith(dbPrefix)) {
			return null;
		}
		const rel = normalized.slice(dbPrefix.length);
		const filePath = path.join(repoRoot, 'assets', 'database', rel);
		if (!fs.existsSync(filePath)) {
			throw new Error(`Database asset not found: ${filePath} (requested "${normalized}")`);
		}
		return { rel, filePath };
	};
	defineGlobal('fetch', async (input, init) => {
		const url = typeof input === 'string' ? input : input && input.url ? input.url : String(input);
		const local = loadLocalDb(url);
		if (local) {
			if (local.rel.endsWith('.json')) {
				const body = fs.readFileSync(local.filePath, 'utf8');
				return new Response(body, {
					status: 200,
					headers: { 'content-type': 'application/json' },
				});
			}
			const body = fs.readFileSync(local.filePath);
			return new Response(body, {
				status: 200,
				headers: { 'content-type': 'application/octet-stream' },
			});
		}
		if (!originalFetch) {
			throw new Error(`Unexpected fetch during spec defaults generation: ${url}`);
		}
		return originalFetch(input, init);
	});
}

function installBrowserGlobals() {
	const localStorageStub = makeStorage();
	const sessionStorageStub = makeStorage();

	const location = {
		protocol: 'https:',
		host: 'localhost',
		hostname: 'localhost',
		port: '',
		origin: 'https://localhost',
		pathname: '/wotlksim/',
		search: '',
		hash: '',
		href: 'https://localhost/wotlksim/',
		assign: noop,
		replace: noop,
		reload: noop,
	};

	const body = makeElementStub('body');
	const head = makeElementStub('head');
	const documentElement = makeElementStub('html');
	documentElement.dir = 'ltr';
	documentElement.lang = 'en';

	const document = {
		baseURI: 'https://localhost/wotlksim/',
		URL: 'https://localhost/wotlksim/',
		documentURI: 'https://localhost/wotlksim/',
		readyState: 'complete',
		visibilityState: 'visible',
		hidden: false,
		dir: 'ltr',
		documentElement,
		body,
		head,
		addEventListener: noop,
		removeEventListener: noop,
		dispatchEvent: () => true,
		querySelector: () => null,
		querySelectorAll: () => [],
		getElementById: () => null,
		getElementsByClassName: () => [],
		getElementsByTagName: () => [],
		createElement: tag => makeElementStub(tag),
		createElementNS: (_ns, tag) => makeElementStub(tag),
		createTextNode: text => ({ nodeValue: text, textContent: text }),
		createDocumentFragment: () => makeElementStub('fragment'),
		createEvent: () => ({ initEvent: noop }),
		execCommand: () => false,
	};

	const navigator = {
		language: 'en-US',
		languages: ['en-US'],
		userAgent: 'node',
		platform: 'node',
		vendor: '',
		maxTouchPoints: 0,
		clipboard: { writeText: async () => {}, readText: async () => '' },
	};

	const windowStub = {
		location,
		document,
		localStorage: localStorageStub,
		sessionStorage: sessionStorageStub,
		navigator,
		matchMedia: query => ({
			matches: false,
			media: query,
			onchange: null,
			addListener: noop,
			removeListener: noop,
			addEventListener: noop,
			removeEventListener: noop,
			dispatchEvent: () => false,
		}),
		addEventListener: noop,
		removeEventListener: noop,
		dispatchEvent: () => false,
		setTimeout,
		clearTimeout,
		setInterval,
		clearInterval,
		requestAnimationFrame: callback => setTimeout(() => callback(Date.now()), 0),
		cancelAnimationFrame: clearTimeout,
		getComputedStyle: () => ({ getPropertyValue: () => '' }),
		open: () => null,
		innerWidth: 1280,
		innerHeight: 720,
		URL,
		console,
	};
	windowStub.window = windowStub;
	windowStub.self = windowStub;

	defineGlobal('window', windowStub);
	defineGlobal('self', windowStub);
	defineGlobal('location', location);
	defineGlobal('document', document);
	defineGlobal('localStorage', localStorageStub);
	defineGlobal('sessionStorage', sessionStorageStub);
	defineGlobal('navigator', navigator);
	defineGlobal('matchMedia', windowStub.matchMedia);
	defineGlobal('addEventListener', noop);
	defineGlobal('removeEventListener', noop);
	defineGlobal('dispatchEvent', () => false);
	defineGlobal('requestAnimationFrame', windowStub.requestAnimationFrame);
	defineGlobal('cancelAnimationFrame', clearTimeout);
	defineGlobal('getComputedStyle', windowStub.getComputedStyle);
	defineGlobal('scrollTo', noop);
	defineGlobal('alert', noop);
	defineGlobal('confirm', () => false);
	defineGlobal('prompt', () => null);
	defineGlobal('HTMLElement', class HTMLElement {});
	defineGlobal('HTMLAnchorElement', class HTMLAnchorElement {});
	defineGlobal('Element', class Element {});
	defineGlobal('customElements', { define: noop, get: () => undefined });
	defineGlobal('ResizeObserver', class {
		observe() {}
		unobserve() {}
		disconnect() {}
	});
	defineGlobal('MutationObserver', class {
		observe() {}
		disconnect() {}
	});
	defineGlobal('IntersectionObserver', class {
		observe() {}
		unobserve() {}
		disconnect() {}
	});
}

function stubBrowserPlugin() {
	const prefix = '\0gen-stub:';
	const modules = {
		'bootstrap': `
			class Stub {}
			export const Tooltip = Stub;
			export const Popover = Stub;
			export const Dropdown = Stub;
			export const Modal = Stub;
			export const Collapse = Stub;
			export const Tab = Stub;
			export const Offcanvas = Stub;
			export default { Tooltip, Popover, Dropdown, Modal, Collapse, Tab, Offcanvas };
		`,
		'tippy.js': `
			const tippy = () => ({ destroy() {}, setContent() {}, show() {}, hide() {}, setProps() {}, enable() {}, disable() {} });
			tippy.setDefaultProps = () => {};
			export default tippy;
		`,
		'chart.js': `
			class StubChart {
				constructor() {}
				destroy() {}
				update() {}
				static register() {}
			}
			export const Chart = StubChart;
			export const registerables = [];
			export default StubChart;
		`,
		'apexcharts': `
			class ApexCharts {
				constructor() {}
				render() { return Promise.resolve(); }
				destroy() {}
				updateOptions() {}
				updateSeries() {}
			}
			export default ApexCharts;
		`,
		'tsx-vanilla': `
			export function element() { return null; }
			export function fragment() { return null; }
			export function ref() { return () => {}; }
			export default { element, fragment, ref };
		`,
	};
	return {
		name: 'gen-spec-defaults-stubs',
		enforce: 'pre',
		resolveId(source) {
			if (Object.prototype.hasOwnProperty.call(modules, source)) {
				return prefix + source;
			}
			return null;
		},
		load(id) {
			if (id.startsWith(prefix)) {
				return modules[id.slice(prefix.length)] ?? null;
			}
			return null;
		},
	};
}

function canonicalize(value) {
	if (Array.isArray(value)) {
		return value.map(canonicalize);
	}
	if (value && typeof value === 'object') {
		const out = {};
		for (const key of Object.keys(value).sort()) {
			out[key] = canonicalize(value[key]);
		}
		return out;
	}
	return value;
}

function canonicalJson(value) {
	return JSON.stringify(canonicalize(value));
}

function findSpecRegistrations() {
	const dirs = [];
	for (const entry of fs.readdirSync(uiRoot, { withFileTypes: true })) {
		if (!entry.isDirectory() || entry.name === 'core') {
			continue;
		}
		const simPath = path.join(uiRoot, entry.name, 'sim.ts');
		if (!fs.existsSync(simPath)) {
			continue;
		}
		const source = fs.readFileSync(simPath, 'utf8');
		const match = source.match(/registerSpecConfig\s*\(\s*Spec\.(\w+)/);
		if (!match) {
			throw new Error(`Could not find registerSpecConfig(Spec.X, ...) in ${simPath}`);
		}
		dirs.push({ directory: entry.name, specEnumName: match[1], source });
	}
	dirs.sort((a, b) => a.directory.localeCompare(b.directory));
	return dirs;
}

function parsePresetImportPaths(source) {
	const paths = [];
	const importRe = /from\s+['"]([^'"]+)['"]/g;
	let match;
	while ((match = importRe.exec(source)) !== null) {
		const importPath = match[1];
		if (/(^|\/)presets(\.js|\.ts)?$/.test(importPath)) {
			paths.push(importPath);
		}
	}
	return paths;
}

function resolveModulePath(directory, importPath) {
	const joined = path.posix.normalize(path.posix.join(directory, importPath));
	const withTs = joined.replace(/\.js$/, '.ts');
	return '/' + (withTs.endsWith('.ts') ? withTs : withTs + '.ts');
}

function convertGlyphs(record) {
	if (!record) {
		return [];
	}
	return Object.entries(record)
		.map(([id, glyph]) => ({ id: Number(id), name: glyph.name }))
		.filter(glyph => Number.isFinite(glyph.id) && typeof glyph.name === 'string')
		.sort((a, b) => a.id - b.id || a.name.localeCompare(b.name));
}

async function main() {
	installBrowserGlobals();
	installFetchStub();

	const server = await createServer({
		root: uiRoot,
		configFile: false,
		logLevel: 'error',
		server: { middlewareMode: true },
		appType: 'custom',
		ssr: { noExternal: ['tsx-vanilla'] },
		define: { __BUILD_ID__: JSON.stringify('gen') },
		plugins: [stubBrowserPlugin()],
	});

	try {
		const common = await server.ssrLoadModule('/core/proto/common.ts');
		const api = await server.ssrLoadModule('/core/proto/api.ts');
		const apl = await server.ssrLoadModule('/core/proto/apl.ts');
		const utils = await server.ssrLoadModule('/core/proto_utils/utils.ts');
		const playerModule = await server.ssrLoadModule('/core/player.ts');
		const factory = await server.ssrLoadModule('/core/talents/factory.ts');
		const constants = await server.ssrLoadModule('/core/constants/other.ts');
		const databaseModule = await server.ssrLoadModule('/core/proto_utils/database.ts');
		const { Database } = databaseModule;

		const {
			Class,
			Cooldowns,
			Debuffs,
			Glyphs,
			HealingModel,
			PartyBuffs,
			Profession,
			RaidBuffs,
			Spec,
			UnitStats,
		} = common;
		const { Player: PlayerProto } = api;
		const { APLRotation, APLRotation_Type: APLRotationType } = apl;
		const {
			isTankSpec,
			isHealingSpec,
			specToClass,
			specToEligibleRaces,
			withSpecProto,
		} = utils;
		const { Player: PlayerUI, getSpecConfig } = playerModule;
		const { classGlyphsConfig } = factory;

		const registrations = findSpecRegistrations();
		if (registrations.length !== 21) {
			throw new Error(`Expected 21 spec directories, found ${registrations.length}: ${registrations.map(r => r.directory).join(', ')}`);
		}

		// Load every spec's sim.ts so its config is registered.
		for (const reg of registrations) {
			await server.ssrLoadModule(`/${reg.directory}/sim.ts`);
		}

		const glyphsByClass = {};
		for (const classValue of Object.values(Class)) {
			if (typeof classValue !== 'number' || classValue === Class.ClassUnknown) {
				continue;
			}
			const config = classGlyphsConfig[classValue] || { majorGlyphs: {}, minorGlyphs: {} };
			glyphsByClass[String(classValue)] = {
				major: convertGlyphs(config.majorGlyphs),
				minor: convertGlyphs(config.minorGlyphs),
			};
		}

		const specs = {};
		const seenSpecValues = new Set();

		for (const reg of registrations) {
			const specValue = Spec[reg.specEnumName];
			if (typeof specValue !== 'number') {
				throw new Error(`Unknown spec enum name ${reg.specEnumName} for directory ${reg.directory}`);
			}
			if (seenSpecValues.has(specValue)) {
				throw new Error(`Spec ${reg.specEnumName} registered by more than one directory`);
			}
			seenSpecValues.add(specValue);

			const cfg = getSpecConfig(specValue);
			if (!cfg || !cfg.defaults || !cfg.presets) {
				throw new Error(`Spec config for ${reg.directory} is incomplete`);
			}

			const tank = isTankSpec(specValue);
			const healing = isHealingSpec(specValue);
			const defaults = cfg.defaults;
			const talents = defaults.talents;
			const other = defaults.other || {};

			const basePlayer = PlayerProto.create({
				class: specToClass[specValue],
				race: specToEligibleRaces[specValue][0],
				consumes: defaults.consumes,
				talentsString: talents.talentsString || '',
				glyphs: talents.glyphs || Glyphs.create(),
				profession1: other.profession1 || Profession.Engineering,
				profession2: other.profession2 || Profession.Jewelcrafting,
				buffs: defaults.individualBuffs,
				reactionTimeMs: 200,
				channelClipDelayMs: other.channelClipDelay || 0,
				inFrontOfTarget: tank,
				distanceFromTarget: other.distanceFromTarget || 0,
				healingModel: HealingModel.create({
					burstWindow: tank ? 6 : 0,
				}),
				rotation: APLRotation.create({
					type: APLRotationType.TypeAuto,
				}),
				cooldowns: Cooldowns.create({
					hpPercentForDefensives: tank ? 0.35 : 0,
				}),
				nibelungAverageCasts: other.nibelungAverageCasts || 11,
			});
			const playerProto = withSpecProto(specValue, basePlayer, defaults.specOptions);

			// Mirror the Totem of Wrath sync done in IndividualSimUI.applyDefaults().
			const raidBuffs = RaidBuffs.clone(defaults.raidBuffs);
			const debuffs = Debuffs.clone(defaults.debuffs);
			const towEnabled = raidBuffs.totemOfWrath || debuffs.totemOfWrath;
			raidBuffs.totemOfWrath = towEnabled;
			debuffs.totemOfWrath = towEnabled;

			// Rotations: all presets plus autoRotation's preset if outside the list.
			const rotations = {};
			const rotationCanonical = new Map();
			const addRotation = (name, rotation) => {
				if (!rotation) {
					throw new Error(`Spec ${reg.directory}: rotation "${name}" is undefined`);
				}
				const key = String(name);
				const json = APLRotation.toJson(rotation);
				const canonical = canonicalJson(json);
				if (Object.prototype.hasOwnProperty.call(rotations, key)) {
					if (rotationCanonical.get(key) !== canonical) {
						throw new Error(`Spec ${reg.directory}: two different rotations are named "${key}"`);
					}
					return;
				}
				rotations[key] = json;
				rotationCanonical.set(key, canonical);
			};

			const knownPresets = [];
			for (const preset of cfg.presets.rotations || []) {
				const rotation = preset.rotation && preset.rotation.rotation;
				knownPresets.push({ name: preset.name, rotation });
				addRotation(preset.name, rotation);
			}

			// Also inspect presets exported by the presets modules imported by
			// sim.ts so an autoRotation preset outside cfg.presets.rotations can be
			// identified by its preset name.
			for (const importPath of parsePresetImportPaths(reg.source)) {
				const modPath = resolveModulePath(reg.directory, importPath);
				const mod = await server.ssrLoadModule(modPath);
				for (const value of Object.values(mod)) {
					if (
						value &&
						typeof value === 'object' &&
						typeof value.name === 'string' &&
						value.rotation &&
						value.rotation.rotation
					) {
						knownPresets.push({ name: value.name, rotation: value.rotation.rotation });
					}
				}
			}

			if (typeof cfg.autoRotation === 'function') {
				if (!defaults.gear || !defaults.gear.items) {
					throw new Error(`Spec ${reg.directory}: missing default gear required for autoRotation`);
				}
				const db = await Database.loadLeftoversIfNecessary(defaults.gear);
				const gear = db.lookupEquipmentSpec(defaults.gear);
				for (const itemSpec of defaults.gear.items) {
					if (itemSpec.id && !db.lookupItemSpec(itemSpec)) {
						throw new Error(`Spec ${reg.directory}: default gear item ${itemSpec.id} missing from database`);
					}
				}
				const autoPlayer = new PlayerUI(specValue, {
					db,
					encounter: { targets: [{}] },
				});
				autoPlayer.setRace(0, specToEligibleRaces[specValue][0]);
				autoPlayer.setTalentsString(0, talents.talentsString || '');
				autoPlayer.setGlyphs(0, talents.glyphs || Glyphs.create());
				autoPlayer.setSpecOptions(0, defaults.specOptions);
				autoPlayer.setConsumes(0, defaults.consumes);
				autoPlayer.setBuffs(0, defaults.individualBuffs);
				autoPlayer.setGear(0, gear);

				const autoRotation = cfg.autoRotation(autoPlayer);
				if (autoRotation) {
					const autoJson = APLRotation.toJson(autoRotation);
					const autoCanonical = canonicalJson(autoJson);
					let preset = knownPresets.find(p => p.rotation === autoRotation);
					if (!preset) {
						preset = knownPresets.find(
							p => p.rotation && canonicalJson(APLRotation.toJson(p.rotation)) === autoCanonical,
						);
					}
					if (preset) {
						addRotation(preset.name, autoRotation);
					} else if (Object.keys(autoJson).length === 0) {
						// Specs like Holy Paladin / Resto Druid / Resto Shaman default to an empty APL.
						addRotation('Auto', autoRotation);
					} else {
						throw new Error(`Spec ${reg.directory}: autoRotation returned a rotation that matches no named preset`);
					}
				}
			}

			const sortedRotations = {};
			for (const name of Object.keys(rotations).sort((a, b) => a.localeCompare(b))) {
				sortedRotations[name] = rotations[name];
			}

			specs[String(specValue)] = {
				spec: specValue,
				specName: reg.specEnumName,
				directory: reg.directory,
				class: specToClass[specValue],
				isTank: tank,
				isHealing: healing,
				epStats: (cfg.epStats || []).map(Number),
				epPseudoStats: (cfg.epPseudoStats || []).map(Number),
				epReferenceStat: Number(cfg.epReferenceStat),
				epWeights: UnitStats.toJson(defaults.epWeights.toProto()),
				playerDefaults: PlayerProto.toJson(playerProto),
				raidBuffs: RaidBuffs.toJson(raidBuffs),
				partyBuffs: PartyBuffs.toJson(defaults.partyBuffs),
				debuffs: Debuffs.toJson(debuffs),
				rotations: sortedRotations,
			};
		}

		const sortedSpecs = {};
		for (const key of Object.keys(specs).sort((a, b) => Number(a) - Number(b))) {
			sortedSpecs[key] = specs[key];
		}
		const sortedGlyphs = {};
		for (const key of Object.keys(glyphsByClass).sort((a, b) => Number(a) - Number(b))) {
			sortedGlyphs[key] = glyphsByClass[key];
		}

		const catalog = {
			currentPhase: Number(constants.CURRENT_PHASE),
			glyphsByClass: sortedGlyphs,
			specs: sortedSpecs,
		};

		// Sanity checks before writing.
		if (Object.keys(sortedSpecs).length !== 21) {
			throw new Error(`Expected 21 specs in catalog, got ${Object.keys(sortedSpecs).length}`);
		}
		for (const [key, spec] of Object.entries(sortedSpecs)) {
			if (!spec.rotations || Object.keys(spec.rotations).length === 0) {
				throw new Error(`Spec ${key} has no rotations`);
			}
			if (!spec.epStats || spec.epStats.length === 0) {
				throw new Error(`Spec ${key} has no epStats`);
			}
			if (!(spec.epReferenceStat > 0)) {
				throw new Error(`Spec ${key} has invalid epReferenceStat ${spec.epReferenceStat}`);
			}
		}

		fs.writeFileSync(outFile, JSON.stringify(catalog, null, 2) + '\n', 'utf8');
		console.log(`Wrote ${outFile} (${Object.keys(sortedSpecs).length} specs, ${Object.keys(sortedGlyphs).length} classes)`);
	} finally {
		await server.close();
	}
}

main().catch(err => {
	console.error(err);
	process.exit(1);
});
