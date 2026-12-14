// Self-contained SVG so the same artwork can be drawn to an exportable canvas.
// Only the numeric variant depends on the account. Never inject a ckey into markup.
function personnelPortrait(ckey) {
    let hash = 0;
    for (const c of (ckey || "").toLowerCase().replace(/[^a-z0-9]/g, "")) {
        hash = (Math.imul(hash, 31) ^ c.charCodeAt(0)) >>> 0;
    }
    const variant = hash % 3;
    const sky = [
        `<path d="M-20 80 420-68M-20 151 526-33M-20 222 620 8M-20 293 620 79M-20 364 620 150M-20 435 620 221M-20 506 620 292"
            stroke="#f4d9a5" stroke-width="34"/>`,
        `<circle cx="394" cy="256" r="229" fill="#da5839"/>
        <path d="M0 332 600 101M0 350 600 119M0 368 600 137" stroke="#f6dfaf" stroke-width="4"/>
        <path d="M40 298V94H91V210H123V54H147V263M508 323V150H566V49H600V360" fill="#101e27"/>
        <path d="M56 114V203M135 77V152M526 169V269M583 72V236" stroke="#efce95" stroke-width="9" stroke-dasharray="6 12"/>`,
        `<circle cx="174" cy="172" r="118" fill="#f4dbad"/>
        <ellipse cx="174" cy="172" rx="252" ry="28" transform="rotate(-27 174 172)" fill="none" stroke="#cf5333" stroke-width="14"/>
        <path d="M0 428 94 329 116 344 220 284 346 390 522 317 600 351V600H0Z" fill="#476270"/>`
    ][variant];
    const gear = [
        `<path fill="#0c1922" stroke="#e5c590" stroke-width="5" d="M141 174 176 43Q227 13 313 38L403 32 472 170Z"/>
        <path fill="#94432b" d="M165 78 184 48 245 37 309 48 244 52Z"/>
        <path fill="#be4932" d="M151 128 442 96 456 127 144 163Z"/>
        <path fill="#0a151d" stroke="#efc891" stroke-width="5" d="M42 207Q75 165 296 136T568 135Q487 135 329 170T42 207Z"/>`,
        `<g stroke="#101c23" stroke-width="9" stroke-linejoin="round">
            <path d="M458 311Q532 315 538 478" fill="none" stroke="#c64329" stroke-width="31"/>
            <path fill="#b63722" d="M447 229Q524 199 532 261L550 367 529 397 483 387 480 350 501 327 490 286 455 290Z"/>
            <path d="M462 244 488 241Q510 239 509 264" fill="none" stroke="#f99560"/>
            <path fill="#f7d9a4" d="M501 453 462 404 458 336 493 291 526 289 572 333 572 403 550 453Z"/>
            <path fill="#314552" d="M462 348 503 316 555 334 572 403 543 434 491 407Z"/>
            <path d="M474 366 511 341 552 353M480 391 518 370 556 381" fill="none"/>
            <path fill="#0e1a21" d="M472 431 576 404 611 601H453Z"/>
        </g>`,
        `<path d="M459 226 507 62M481 242 555 153" stroke="#efd9aa" stroke-width="6"/>
        <circle cx="508" cy="59" r="10" fill="#f85130"/>
        <path fill="#ce5032" d="M162 258 368 221 336 261 158 278Z"/>
        <path fill="#fff0ba" d="M163 258 358 227 277 248Z"/>`
    ][variant];
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="600" height="600" viewBox="0 0 600 600">
    <defs>
        <pattern id="dot" width="7" height="7" patternUnits="userSpaceOnUse"><circle cx="3" cy="3" r="1.6" fill="#0b151b"/></pattern>
        <pattern id="line" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(37)"><path d="M0 0V6" stroke="#132633" stroke-width="3"/></pattern>
        <path id="star" fill="#ffebba" d="M0-17 3-3 15 0 3 3 0 17-3 3-15 0-3-3Z"/>
    </defs>
    <rect width="600" height="600" fill="#233944"/>${sky}
    <rect width="600" height="600" fill="url(#dot)" opacity=".55"/>
    <use href="#star" x="62" y="56"/><use href="#star" x="546" y="105"/><use href="#star" x="76" y="302"/>
    <g stroke="#0b171e" stroke-width="10" stroke-linejoin="round">
        <path fill="#152632" d="M-14 600 21 492 155 398 212 348 474 323 600 457 620 612Z"/>
        <path fill="#e7c28e" d="M144 239Q164 85 318 78 490 67 497 242L465 351 369 433 238 442 159 368Z"/>
        <path fill="#3b5560" d="M310 88Q456 91 477 221L420 339 271 406 221 408 401 428 498 310 495 205 434 107Z"/>
        <path fill="#101b23" stroke="#f8ddab" stroke-width="6" d="M134 237Q160 171 327 158L396 191 362 329 177 377Q120 355 134 237Z"/>
        <path fill="#405a65" stroke="none" d="M146 269Q157 187 326 170L269 219 222 226 146 298Z"/>
        <path fill="#fce4b7" stroke="none" d="M151 250Q167 205 257 189L185 236ZM150 268 213 229 185 261ZM217 231 286 184 295 184 237 228Z"/>
        <path fill="#ce4a2b" stroke="none" d="M179 355 318 278 346 300 240 327Z"/>
        <path fill="#09151e" d="M381 212 462 172 499 227 477 325 401 350 358 311Z"/>
        <circle cx="424" cy="266" r="51" fill="#c69965"/><circle cx="424" cy="266" r="37" fill="#324855"/>
        <circle cx="424" cy="266" r="20" fill="#d24c2f"/>
        <path fill="#f3ce93" d="M147 361 191 380 343 341 375 359 318 401 218 432 173 406Z"/>
        <path d="M198 398 320 365" fill="none"/>
        <path fill="#b17c50" d="M-16 596 8 518 134 381 233 475 169 606Z"/>
        <path fill="#e2be87" d="M208 618 259 479 512 314 477 410 578 453 461 607Z"/>
        <path fill="#203540" d="M267 544 463 393 410 451 494 456 346 609H236Z"/>
        <path fill="#c54a2f" d="M135 596 231 470 257 490 216 602Z"/>
    </g>
    <path fill="url(#line)" d="M5 591 130 400 207 485 98 600ZM241 579 311 451 492 341 447 424Z"/>
    <path d="M385 336Q464 418 319 557" fill="none" stroke="#0a151e" stroke-width="40"/>
    <path d="M385 336Q464 418 319 557" fill="none" stroke="#d9b789" stroke-width="24" stroke-dasharray="4 6"/>
    <use href="#star" x="294" y="270"/>${gear}
    <rect width="600" height="600" fill="url(#dot)" opacity=".17"/>
    </svg>`;
    return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
}
