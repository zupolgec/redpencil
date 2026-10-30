// Asks the extension to put the review panel on this page, if the site is under review: the page
// itself, or the page in the phone view of review.py (a frame named rv-phone), not other frames.
if (window === top || window.name === "rv-phone") chrome.runtime.sendMessage("review");
