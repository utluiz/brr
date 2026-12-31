// A click on a picture opens it at its full size, as the wiki of GitHub does:
// a picture of the whole window is shown smaller than it was taken.
if (typeof document !== 'undefined') {
  document.addEventListener('click', (event) => {
    const picture = event.target instanceof Element && event.target.closest('.markdown img');
    if (picture) window.open(picture.currentSrc || picture.src, '_blank', 'noopener');
  });
}
