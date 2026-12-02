<script lang="ts">
	import '../app.css';
	import '@fontsource/ibm-plex-mono/200.css';
	import '@fontsource/ibm-plex-mono/300.css';
	import '@fontsource/ibm-plex-mono/400.css';
	import '@fontsource-variable/manrope';
	import { app } from '#lib/app.svelte.js';
	import SignIn from '#lib/components/SignIn.svelte';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	$effect(() => {
		if (app.theme === 'system') delete document.documentElement.dataset.theme;
		else document.documentElement.dataset.theme = app.theme;
	});

	// Safari ignores `user-scalable=no` and `touch-action` for pinches, so cancel its gestures.
	$effect(() => {
		const cancel = (ev: Event) => ev.preventDefault();
		document.addEventListener('gesturestart', cancel);
		return () => document.removeEventListener('gesturestart', cancel);
	});

	// An installed app is rarely loaded afresh, so look for a new release each time it comes to
	// the front. A new worker takes over at once, and the page reloads to run the release it
	// serves. The first worker of a device replaces none, so that install does not reload, but
	// every worker after it does, even in the tab that saw the install.
	$effect(() => {
		if (!('serviceWorker' in navigator)) return;
		const { serviceWorker } = navigator;
		let hadController = serviceWorker.controller !== null;
		let reloading = false;

		const update = async () => {
			if (document.hidden) return;
			try {
				const registration = await serviceWorker.getRegistration();
				await registration?.update();
			} catch {
				// Offline, or the server is restarting: the next time the app comes to the front asks again.
			}
		};
		const reload = () => {
			const replaced = hadController;
			hadController = true;
			if (!replaced || reloading) return;
			reloading = true;
			location.reload();
		};

		document.addEventListener('visibilitychange', update);
		serviceWorker.addEventListener('controllerchange', reload);
		return () => {
			document.removeEventListener('visibilitychange', update);
			serviceWorker.removeEventListener('controllerchange', reload);
		};
	});
</script>

<svelte:head>
	<title>HumiFocus</title>
</svelte:head>

{#if !app.ready}
	<!-- Without a cached state, wait for the first server response instead of flashing sign-in. -->
{:else if app.user}
	{@render children()}
{:else}
	<SignIn />
{/if}
