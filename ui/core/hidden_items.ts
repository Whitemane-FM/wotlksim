// wotlksim: items that exist in the database (and the sim) but are hidden on the
// website for now. Remove an ID from this list (or empty it) to show it again.
export const HIDDEN_ITEM_IDS = new Set<number>([
	// Atiesh, Greatstaff of the Guardian (all class versions and upgrades)
	132005, // Priest
	132006, // Druid
	132007, // Mage
	130024, // Warlock
	315015, // Priest, upgrade 2/2
	315016, // Druid, upgrade 2/2
	315003, // Mage, upgrade 2/2
	// Warglaive of Azzinoth, Whitemane version (ilvl 245, Rogue)
	131001, // Main Hand
	131002, // Off Hand
	// Whitemane custom legendaries from the client cache (04.12.2026)
	130023, // Atiesh (Mage version)
	130025, // Atiesh (Priest version)
	130026, // Atiesh (Druid version)
	130043, // Thori'dal, the Stars' Fury (232)
	132003, // Thunderfury (264)
]);
