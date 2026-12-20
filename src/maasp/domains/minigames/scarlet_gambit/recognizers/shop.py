from __future__ import annotations

import time
from pathlib import Path

import numpy as np
from maa.context import Context
from maa.custom_recognition import CustomRecognition
from maa.define import Rect

from maasp.platform.telemetry import RunTelemetry

from ..catalog import CatalogRegistry, UnknownItemLogger
from ..models import ShopItemSnapshot, ShopSnapshot
from .base import BaseCustomRecognition
from .layout import ShopSlotSpec, UILayout, load_edition_tokens, load_ui_layout

# Dynamically loaded from resource/data/ui_layout.json (zero hardcoded coordinates)
SHOP_SLOTS: tuple[ShopSlotSpec, ...] = load_ui_layout().shop_slots


class ShopReaderRecognition(BaseCustomRecognition):
    """Data-driven bilingual Table Service shop reader with CatalogRegistry & UnknownItemLogger hooks."""

    NAME = "SGShopReader"

    def __init__(
        self,
        *,
        layout: UILayout | None = None,
        resource_dir: Path | None = None,
        preferred_locale: str | None = None,
        unknown_items_log_path: Path | None = None,
        telemetry: RunTelemetry | None = None,
    ) -> None:
        super().__init__()
        self._resource_dir = resource_dir
        self._layout = layout or load_ui_layout(resource_dir, preferred_locale=preferred_locale)
        self._edition_tokens = load_edition_tokens(resource_dir)
        self._unknown_items_log_path = unknown_items_log_path
        self._telemetry = telemetry
        self._catalog: CatalogRegistry = CatalogRegistry.load(resource_dir)
        self._unknown_logger: UnknownItemLogger | None = (
            UnknownItemLogger(unknown_items_log_path, catalog=self._catalog)
            if unknown_items_log_path is not None
            else None
        )

    @property
    def layout(self) -> UILayout:
        return self._layout

    def set_telemetry(self, telemetry: RunTelemetry | None) -> None:
        self._telemetry = telemetry

    def set_unknown_items_log_path(self, path: Path | None) -> None:
        self._unknown_items_log_path = path
        self._unknown_logger = UnknownItemLogger(path, catalog=self._catalog) if path is not None else None

    def _log_unknown_item(self, item: ShopItemSnapshot) -> None:
        """Append an uncataloged shop item sighting to logs/unknown_items.jsonl via UnknownItemLogger."""
        if self._unknown_logger is None or item.sold or not item.name:
            return
        self._unknown_logger.log(
            kind=item.kind,
            name=item.name,
            description=item.description,
            rarity=item.rarity,
            price=item.price,
            edition=item.edition,
        )

    def _lookup_catalog_entry(
        self,
        name: str,
        description: str,
        inferred_kind: str,
    ) -> tuple[str, str | None]:
        """Resolve item against CatalogRegistry (returns `(resolved_kind, catalog_id | None)`)."""
        if not name:
            return inferred_kind, None

        catalog = self._catalog
        search_order = [inferred_kind] + [k for k in ("informant", "drink", "wax_seal") if k != inferred_kind]
        for kind in search_order:
            if kind == "informant":
                entry = catalog.find_informant(name, description=description)
            elif kind == "drink":
                entry = catalog.find_drink(name, description=description)
            else:
                entry = catalog.find_wax_seal(name, description=description)
            if entry is not None:
                return kind, entry.id
        return inferred_kind, None

    def _parse_slot(
        self,
        context: Context,
        image: np.ndarray,
        geom: ShopSlotSpec,
        insider_info: int | None,
    ) -> ShopItemSnapshot:
        layout = self._layout
        results = self.run_ocr(context, image, roi=geom.text_roi)
        lines = sorted(
            [r for r in results if r.score >= 0.45 and r.text.strip()],
            key=lambda r: (int(r.box[1]) // 12, int(r.box[0])),
        )
        texts = [r.text.strip() for r in lines]
        joined = " ".join(texts)

        has_purchase = any(layout.match_keyword(t, "purchase") is not None for t in texts)
        is_sold_out = layout.match_keyword(joined, "sold_out") is not None
        if not texts or is_sold_out or not has_purchase:
            return ShopItemSnapshot(
                slot_index=geom.slot_index,
                kind=geom.default_kind,
                box=geom.full_box,
                purchase_point=geom.purchase_point,
                sold=True,
                affordable=False,
            )

        price: int | None = None
        for t in texts:
            price = layout.parse_purchase_price(self.normalize_digit_text(t))
            if price is not None:
                break

        if price is None:
            tight = self.run_ocr_crop(
                context,
                image,
                geom.price_roi,
                scale=2,
                max_channel=True,
                only_rec=True,
            )
            price = self.extract_first_int([r.text for r in tight if r.score >= 0.35])

        name = ""
        rarity = ""
        desc_parts: list[str] = []

        header_y_limit = geom.text_roi[1] + 34
        footer_y_limit = geom.text_roi[1] + 106

        for r in lines:
            txt = r.text.strip()
            rx, ry = int(r.box[0]), int(r.box[1])
            if layout.match_keyword(txt, "purchase") is not None or ry >= footer_y_limit:
                continue

            matched_rarity = layout.match_rarity(txt)
            if matched_rarity and rx >= geom.text_roi[0] + 125 and ry < header_y_limit:
                rarity = matched_rarity
                continue

            if not name and ry < header_y_limit:
                name = txt
                continue

            desc_parts.append(txt)

        if not name and desc_parts:
            name = desc_parts.pop(0)

        description = " ".join(desc_parts)
        inferred_kind = self._infer_kind(name, rarity, description, geom.default_kind, layout=layout)
        resolved_kind, catalog_id = self._lookup_catalog_entry(name, description, inferred_kind)
        edition = layout.detect_edition(description, extra_edition_tokens=self._edition_tokens)
        affordable = (insider_info >= price) if (insider_info is not None and price is not None) else None

        item = ShopItemSnapshot(
            slot_index=geom.slot_index,
            kind=resolved_kind,
            box=geom.full_box,
            purchase_point=geom.purchase_point,
            name=name,
            catalog_id=catalog_id,
            rarity=rarity,
            description=description,
            price=price,
            edition=edition,
            sold=False,
            affordable=affordable,
        )
        if catalog_id is None:
            self._log_unknown_item(item)
        return item

    @staticmethod
    def _infer_kind(
        name: str,
        rarity: str,
        description: str,
        default_kind: str,
        *,
        layout: UILayout | None = None,
    ) -> str:
        """Infer Table Service item kind dynamically from bilingual keywords in ui_layout.json."""
        ui = layout or load_ui_layout()

        if ui.match_keyword(description, "drink_desc_hints") is not None or (
            not rarity and ui.match_keyword(name, "drink_name_hints") is not None
        ):
            return "drink"

        if rarity:
            return "informant"

        if ui.match_keyword(description, "wax_seal_desc_hints") is not None:
            return "wax_seal"

        return default_kind

    def read_shop(
        self,
        context: Context,
        image: np.ndarray,
        *,
        custom_rois: dict[str, list[int]] | None = None,
    ) -> ShopSnapshot:
        """Read full Table Service shop state from a 1280x720 BGR image."""
        t0 = time.perf_counter()
        snapshot = self._read_shop_impl(context, image, custom_rois=custom_rois)
        if self._telemetry is not None:
            self._telemetry.record_shop_read((time.perf_counter() - t0) * 1000.0)
        return snapshot

    def _read_shop_impl(
        self,
        context: Context,
        image: np.ndarray,
        *,
        custom_rois: dict[str, list[int]] | None = None,
    ) -> ShopSnapshot:
        layout = self._layout
        snapshot = ShopSnapshot(
            reroll_point=layout.button("shop_reroll"),
            next_round_point=layout.button("shop_next_round"),
        )

        if custom_rois:
            for field_name, coords in custom_rois.items():
                if len(coords) != 4:
                    continue
                roi_rect = (int(coords[0]), int(coords[1]), int(coords[2]), int(coords[3]))
                results = self.run_ocr(context, image, roi=roi_rect)
                texts = [r.text.strip() for r in results if r.text.strip()]
                snapshot.raw_ocr[field_name] = texts
                val = self.extract_first_int(texts)
                if field_name in ("currency", "insider_info"):
                    snapshot.insider_info = val
                elif field_name == "reroll_cost":
                    snapshot.reroll_cost = val
            return snapshot

        mon_res = self.run_ocr(context, image, roi=layout.roi("shop_insider_info"))
        mon_texts = [r.text.strip() for r in mon_res if r.score >= 0.45 and r.text.strip()]
        snapshot.raw_ocr["insider_info"] = mon_texts
        bankroll_texts = [t for t in mon_texts if not t.startswith("+") and not t.startswith("-")]
        snapshot.insider_info = self.extract_first_int(bankroll_texts)

        reroll_res = self.run_ocr_crop(
            context,
            image,
            layout.roi("shop_reroll_cost"),
            scale=2,
            max_channel=True,
            only_rec=True,
        )
        reroll_texts = [r.text.strip() for r in reroll_res if r.score >= 0.4 and r.text.strip()]
        snapshot.raw_ocr["reroll_cost"] = reroll_texts
        snapshot.reroll_cost = self.extract_first_int(reroll_texts)

        inf_res = self.run_ocr(context, image, roi=layout.roi("shop_informants_count"))
        inf_texts = [r.text.strip() for r in inf_res if r.text.strip()]
        snapshot.raw_ocr["informants"] = inf_texts
        inf_frac = self.extract_fraction(inf_texts)
        if inf_frac is not None:
            snapshot.informants_count, snapshot.informants_max = inf_frac

        seal_res = self.run_ocr(context, image, roi=layout.roi("shop_wax_seals_count"))
        seal_texts = [r.text.strip() for r in seal_res if r.text.strip()]
        snapshot.raw_ocr["wax_seals"] = seal_texts
        seal_frac = self.extract_fraction(seal_texts)
        if seal_frac is not None:
            snapshot.wax_seals_count, snapshot.wax_seals_max = seal_frac

        for geom in layout.shop_slots:
            item = self._parse_slot(context, image, geom, snapshot.insider_info)
            snapshot.items.append(item)

        return snapshot

    def analyze(
        self,
        context: Context,
        argv: CustomRecognition.AnalyzeArg,
    ) -> CustomRecognition.AnalyzeResult:
        params = self.parse_param(argv.custom_recognition_param)
        custom_rois = params.get("rois")
        snapshot = self.read_shop(context, argv.image, custom_rois=custom_rois)

        box = (
            argv.roi
            if argv.roi.w > 0 and argv.roi.h > 0
            else Rect(0, 0, int(argv.image.shape[1]), int(argv.image.shape[0]))
        )
        return CustomRecognition.AnalyzeResult(
            box=box,
            detail=snapshot.to_detail(),
        )
