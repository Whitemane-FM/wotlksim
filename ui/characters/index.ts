interface MeResponse {
	user: {
		discordUserId: string;
		username: string;
		avatar: string;
	};
	csrfToken: string;
}

interface CharacterSummary {
	id: string;
	name: string;
	realm: string;
	class: number;
	className: string;
	spec: number;
	specName: string;
	specDirectory: string;
	isDefault: boolean;
	createdAt: string;
	updatedAt: string;
}

interface SpecSummary {
	spec: number;
	specName: string;
	directory: string;
	class: number;
	className: string;
}

interface CharactersResponse {
	characters: CharacterSummary[];
}

interface SpecsResponse {
	specs: SpecSummary[];
}

interface CharacterResponse {
	character: CharacterSummary;
}

interface ImportCharacterResponse {
	character: CharacterSummary;
	created: boolean;
}

type NoticeKind = 'success' | 'error';

interface Notice {
	kind: NoticeKind;
	text: string;
}

let csrfToken = '';
let characters: CharacterSummary[] = [];
let specs: SpecSummary[] = [];
let addonDraft = '';
let notice: Notice | null = null;

function createElement<K extends keyof HTMLElementTagNameMap>(
	tag: K,
	options?: { className?: string; text?: string },
): HTMLElementTagNameMap[K] {
	const element = document.createElement(tag);
	if (options?.className) {
		element.className = options.className;
	}
	if (options?.text !== undefined) {
		element.textContent = options.text;
	}
	return element;
}

function errorMessage(error: unknown): string {
	if (error instanceof Error) {
		return error.message;
	}
	return String(error);
}

function setBody(container: HTMLElement): void {
	document.body.replaceChildren(container);
}

function createBackLink(): HTMLAnchorElement {
	const link = createElement('a', { className: 'characters-back-link', text: 'Powrót do symulatora' });
	link.href = '/wotlksim/';
	return link;
}

function renderLogin(): void {
	csrfToken = '';
	const page = createElement('div', { className: 'characters-page characters-login' });

	const title = createElement('h1', { text: 'Moje postaci' });
	const info = createElement('p', {
		text: 'Zaloguj się przez Discord, aby zarządzać swoimi postaciami.',
	});

	const actions = createElement('div', { className: 'characters-login-actions' });
	const loginLink = createElement('a', {
		className: 'btn btn-primary characters-login-link',
		text: 'Zaloguj przez Discord',
	});
	loginLink.href = '/auth/discord';
	actions.append(loginLink, createBackLink());

	page.append(title, info, actions);
	setBody(page);
}

function renderFatalError(message: string): void {
	const page = createElement('div', { className: 'characters-page characters-login' });
	const title = createElement('h1', { text: 'Moje postaci' });
	const error = createElement('p', {
		className: 'characters-notice characters-notice--error',
		text: message,
	});
	const actions = createElement('div', { className: 'characters-login-actions' });
	actions.append(createBackLink());
	page.append(title, error, actions);
	setBody(page);
}

async function readError(response: Response): Promise<string> {
	try {
		const body = (await response.json()) as { error?: unknown };
		if (typeof body.error === 'string' && body.error.length > 0) {
			return body.error;
		}
	} catch {
		// Fall back to the HTTP status below when the body is not JSON.
	}
	return `HTTP ${response.status}`;
}

async function apiRequest(path: string, init: RequestInit = {}): Promise<Response | null> {
	const response = await fetch(path, {
		credentials: 'same-origin',
		...init,
	});
	if (response.status === 401) {
		renderLogin();
		return null;
	}
	return response;
}

function mutationRequest(path: string, method: string, body?: unknown): Promise<Response | null> {
	const headers: Record<string, string> = {
		'X-CSRF-Token': csrfToken,
	};
	const init: RequestInit = { method, headers };
	if (body !== undefined) {
		headers['Content-Type'] = 'application/json';
		init.body = JSON.stringify(body);
	}
	return apiRequest(path, init);
}

function showNoticeError(text: string): void {
	notice = { kind: 'error', text };
	renderDashboard();
}

async function refreshCharacters(): Promise<void> {
	try {
		const response = await apiRequest('/api/characters');
		if (!response) {
			return;
		}
		if (!response.ok) {
			showNoticeError(await readError(response));
			return;
		}
		const body = (await response.json()) as CharactersResponse;
		characters = body.characters ?? [];
		renderDashboard();
	} catch (error) {
		showNoticeError(errorMessage(error));
	}
}

function openCharacter(character: CharacterSummary): void {
	window.location.href = `/wotlksim/${character.specDirectory}/?character=${encodeURIComponent(character.id)}`;
}

async function handleImport(event: Event): Promise<void> {
	event.preventDefault();
	notice = null;
	try {
		const response = await mutationRequest('/api/characters/import', 'POST', { addon: addonDraft });
		if (!response) {
			return;
		}
		if (!response.ok) {
			showNoticeError(await readError(response));
			return;
		}
		const body = (await response.json()) as ImportCharacterResponse;
		addonDraft = '';
		notice = {
			kind: 'success',
			text: body.created
				? `Zaimportowano postać ${body.character.name}.`
				: `Zaktualizowano postać ${body.character.name}.`,
		};
		await refreshCharacters();
	} catch (error) {
		showNoticeError(errorMessage(error));
	}
}

async function handleSetDefault(character: CharacterSummary): Promise<void> {
	notice = null;
	try {
		const response = await mutationRequest(
			`/api/characters/${encodeURIComponent(character.id)}/default`,
			'POST',
		);
		if (!response) {
			return;
		}
		if (!response.ok) {
			showNoticeError(await readError(response));
			return;
		}
		notice = { kind: 'success', text: `Ustawiono ${character.name} jako domyślną postać.` };
		await refreshCharacters();
	} catch (error) {
		showNoticeError(errorMessage(error));
	}
}

async function handleChangeSpec(character: CharacterSummary, select: HTMLSelectElement): Promise<void> {
	const spec = Number(select.value);
	if (!Number.isFinite(spec)) {
		return;
	}
	notice = null;
	try {
		const response = await mutationRequest(
			`/api/characters/${encodeURIComponent(character.id)}/spec`,
			'PUT',
			{ spec },
		);
		if (!response) {
			return;
		}
		if (!response.ok) {
			showNoticeError(await readError(response));
			return;
		}
		const body = (await response.json()) as CharacterResponse;
		const directory = body.character?.specDirectory;
		if (!directory) {
			showNoticeError('Nie udało się ustalić katalogu nowego speca.');
			return;
		}
		window.location.href = `/wotlksim/${directory}/?character=${encodeURIComponent(character.id)}`;
	} catch (error) {
		showNoticeError(errorMessage(error));
	}
}

async function handleDelete(character: CharacterSummary): Promise<void> {
	if (!window.confirm(`Czy na pewno usunąć postać ${character.name}?`)) {
		return;
	}
	notice = null;
	try {
		const response = await mutationRequest(
			`/api/characters/${encodeURIComponent(character.id)}`,
			'DELETE',
		);
		if (!response) {
			return;
		}
		if (!response.ok) {
			showNoticeError(await readError(response));
			return;
		}
		notice = { kind: 'success', text: `Usunięto postać ${character.name}.` };
		await refreshCharacters();
	} catch (error) {
		showNoticeError(errorMessage(error));
	}
}

async function handleLogout(event: Event): Promise<void> {
	event.preventDefault();
	notice = null;
	try {
		const response = await mutationRequest('/api/auth/logout', 'POST');
		if (!response) {
			return;
		}
		if (!response.ok) {
			showNoticeError(await readError(response));
			return;
		}
		window.location.reload();
	} catch (error) {
		showNoticeError(errorMessage(error));
	}
}

function buildImportSection(): HTMLElement {
	const section = createElement('section', { className: 'characters-section characters-import' });
	const heading = createElement('h2', { text: 'Import z addona' });
	const form = createElement('form', { className: 'characters-import-form' });

	const textLabel = createElement('label', { text: 'Dane addona (JSON lub tekst z eksportu)' });
	textLabel.htmlFor = 'addon-data';
	const textarea = createElement('textarea');
	textarea.id = 'addon-data';
	textarea.rows = 8;
	textarea.placeholder = 'Wklej dane z addona /wowsims export...';
	textarea.value = addonDraft;
	textarea.addEventListener('input', () => {
		addonDraft = textarea.value;
	});

	const fileRow = createElement('div', { className: 'characters-import-file' });
	const fileLabel = createElement('label', { text: 'Albo wczytaj z pliku:' });
	fileLabel.htmlFor = 'addon-file';
	const fileInput = createElement('input');
	fileInput.type = 'file';
	fileInput.id = 'addon-file';
	fileInput.accept = '.json,.txt';
	fileInput.addEventListener('change', () => {
		const file = fileInput.files?.[0];
		if (!file) {
			return;
		}
		void file
			.text()
			.then((text) => {
				addonDraft = text;
				textarea.value = text;
			})
			.catch((error) => {
				showNoticeError(errorMessage(error));
			});
	});
	fileRow.append(fileLabel, fileInput);

	const submit = createElement('button', {
		className: 'btn btn-primary characters-import-submit',
		text: 'Importuj z addona',
	});
	submit.type = 'submit';

	form.append(textLabel, textarea, fileRow, submit);
	form.addEventListener('submit', (event) => {
		void handleImport(event);
	});
	section.append(heading, form);
	return section;
}

function buildCharacterCard(character: CharacterSummary): HTMLElement {
	const card = createElement('article', { className: 'character-card' });

	const info = createElement('div', { className: 'character-info' });
	const nameRow = createElement('div', { className: 'character-name-row' });
	nameRow.append(createElement('h3', { className: 'character-name', text: character.name }));
	if (character.isDefault) {
		nameRow.append(createElement('span', { className: 'character-badge', text: 'Domyślna' }));
	}

	const meta = createElement('div', { className: 'character-meta' });
	meta.append(
		createElement('span', { className: 'character-class', text: character.className }),
		createElement('span', { className: 'character-meta-sep', text: '•' }),
		createElement('span', { className: 'character-spec-name', text: character.specName }),
		createElement('span', { className: 'character-meta-sep', text: '•' }),
		createElement('span', { className: 'character-spec-directory', text: character.specDirectory }),
	);
	info.append(nameRow, meta);

	const actions = createElement('div', { className: 'character-actions' });

	const openButton = createElement('button', {
		className: 'btn btn-primary character-open',
		text: 'Otwórz',
	});
	openButton.type = 'button';
	openButton.addEventListener('click', () => openCharacter(character));
	actions.append(openButton);

	if (!character.isDefault) {
		const defaultButton = createElement('button', {
			className: 'btn btn-secondary character-set-default',
			text: 'Ustaw domyślną',
		});
		defaultButton.type = 'button';
		defaultButton.addEventListener('click', () => {
			void handleSetDefault(character);
		});
		actions.append(defaultButton);
	}

	const specControl = createElement('div', { className: 'character-spec-control' });
	const select = createElement('select', { className: 'character-spec-select' });
	select.setAttribute('aria-label', `Spec dla ${character.name}`);
	let hasSelectedOption = false;
	for (const spec of specs) {
		if (spec.class !== character.class) {
			continue;
		}
		const option = createElement('option', { text: spec.specName });
		option.value = String(spec.spec);
		if (spec.spec === character.spec) {
			option.selected = true;
			hasSelectedOption = true;
		}
		select.append(option);
	}
	if (!hasSelectedOption) {
		const option = createElement('option', { text: character.specName });
		option.value = String(character.spec);
		option.selected = true;
		select.append(option);
	}
	const specButton = createElement('button', {
		className: 'btn btn-secondary character-change-spec',
		text: 'Zmień spec',
	});
	specButton.type = 'button';
	specButton.addEventListener('click', () => {
		void handleChangeSpec(character, select);
	});
	specControl.append(select, specButton);
	actions.append(specControl);

	const deleteButton = createElement('button', {
		className: 'btn btn-danger character-delete',
		text: 'Usuń',
	});
	deleteButton.type = 'button';
	deleteButton.addEventListener('click', () => {
		void handleDelete(character);
	});
	actions.append(deleteButton);

	card.append(info, actions);
	return card;
}

function buildCharacterList(): HTMLElement {
	const section = createElement('section', { className: 'characters-section characters-list' });
	section.append(createElement('h2', { text: 'Postacie' }));
	if (characters.length === 0) {
		section.append(
			createElement('p', {
				className: 'characters-empty',
				text: 'Brak zaimportowanych postaci. Dodaj postać z addona powyżej.',
			}),
		);
		return section;
	}
	const grid = createElement('div', { className: 'characters-grid' });
	for (const character of characters) {
		grid.append(buildCharacterCard(character));
	}
	section.append(grid);
	return section;
}

function renderDashboard(): void {
	const page = createElement('div', { className: 'characters-page' });

	const header = createElement('header', { className: 'characters-header' });
	const title = createElement('h1', { text: 'Moje postaci' });
	const headerActions = createElement('div', { className: 'characters-header-actions' });
	const logoutLink = createElement('a', { className: 'characters-logout', text: 'Wyloguj' });
	logoutLink.href = '#';
	logoutLink.addEventListener('click', (event) => {
		void handleLogout(event);
	});
	headerActions.append(createBackLink(), logoutLink);
	header.append(title, headerActions);

	page.append(header);

	if (notice) {
		const noticeElement = createElement('div', {
			className: `characters-notice characters-notice--${notice.kind}`,
			text: notice.text,
		});
		noticeElement.setAttribute('role', notice.kind === 'error' ? 'alert' : 'status');
		page.append(noticeElement);
	}

	page.append(buildImportSection(), buildCharacterList());
	setBody(page);
}

async function init(): Promise<void> {
	try {
		const meResponse = await fetch('/api/me', { credentials: 'same-origin' });
		if (meResponse.status === 401) {
			renderLogin();
			return;
		}
		if (!meResponse.ok) {
			renderFatalError(`Nie udało się pobrać danych użytkownika (${await readError(meResponse)}).`);
			return;
		}
		const me = (await meResponse.json()) as MeResponse;
		csrfToken = me.csrfToken;

		const charactersResponse = await apiRequest('/api/characters');
		if (!charactersResponse) {
			return;
		}
		if (!charactersResponse.ok) {
			renderFatalError(`Nie udało się pobrać listy postaci (${await readError(charactersResponse)}).`);
			return;
		}
		const specsResponse = await apiRequest('/api/specs');
		if (!specsResponse) {
			return;
		}
		if (!specsResponse.ok) {
			renderFatalError(`Nie udało się pobrać listy speców (${await readError(specsResponse)}).`);
			return;
		}

		const charactersBody = (await charactersResponse.json()) as CharactersResponse;
		const specsBody = (await specsResponse.json()) as SpecsResponse;
		characters = charactersBody.characters ?? [];
		specs = specsBody.specs ?? [];
		renderDashboard();
	} catch (error) {
		renderFatalError(`Błąd połączenia: ${errorMessage(error)}`);
	}
}

void init();
