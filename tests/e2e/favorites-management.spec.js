import {test, expect} from '../fixtures/isolated-fixture.js';
import {TestSetupHelper} from '../utils/test-setup-helper.js';
import {TestHelpers} from '../utils/test-helpers.js';
import {buildManagedUser as createManagedUser} from '../utils/isolated-user-helper.js';

test.describe('Favorites Management Page', () => {

    test.describe('Page Load and Initial State', () => {
        test('should display favorites management page correctly', async ({
                                                                              page,
                                                                              isolatedUsers,
                                                                              dbManager,
                                                                              mapMode
                                                                          }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Verify we're on the favorites page
            await expect.poll(() => favoritesPage.isOnFavoritesPage()).toBe(true);

            // Verify bulk mode is off by default
            await expect.poll(() => favoritesPage.isBulkModeEnabled()).toBe(false);

            // Verify no pending favorites initially
            await expect.poll(() => favoritesPage.isSavePendingButtonVisible()).toBe(false);

            // Verify table is empty initially
            await expect.poll(() => favoritesPage.isTableEmpty()).toBe(true);
        });

        test('should display existing favorites on page load', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create test favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 2, 1);

            // Reload page to see favorites
            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Verify favorites appear in table
            await expect.poll(
                () => favoritesPage.getTableRowCount(),
                {timeout: 20000}
            ).toBe(3); // 2 points + 1 area

            // Verify favorite point markers appear on map (should be 2)
            await expect.poll(
                () => favoritesPage.countFavoriteMarkers(),
                {timeout: 20000}
            ).toBe(2);

            // Verify favorite area markers appear on map (should be 1)
            await expect.poll(
                () => favoritesPage.countFavoriteAreas(),
                {timeout: 20000}
            ).toBe(1);
        });

        test('should display favorites on map', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create test favorites
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Map Test Point',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Verify marker appears on map
            await expect.poll(
                () => favoritesPage.countFavoriteMarkers(),
                {timeout: 20000}
            ).toBe(1);

            // Verify marker is visible
            const marker = page.locator('.favorite-marker-icon').first();
            await expect.poll(() => marker.isVisible()).toBe(true);
        });
    });

    test.describe('Add Favorite Point - Immediate Save Mode', () => {
        test('should add favorite point via map context menu', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            // Add favorite point
            await favoritesPage.addFavoritePointWorkflow(300, 300, 'Test Favorite Point');

            // Wait for timeline regeneration

            // Verify success toast

            // Verify database
            await expect.poll(
                () => TestSetupHelper.countFavorites(dbManager, user.id),
                {timeout: 30000}
            ).toBe(initialCount + 1);

            // Verify favorite appears in table
            await expect.poll(
                () => favoritesPage.getTableRowCount(),
                {timeout: 20000}
            ).toBe(1);
        });

        test('should cancel add favorite dialog', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            // Start add favorite workflow
            await favoritesPage.rightClickOnMap(300, 300);
            await favoritesPage.waitForMapContextMenu();
            await favoritesPage.clickContextMenuItem('Add to Favorites');

            await favoritesPage.fillAddDialog('Unsaved favorite');
            await favoritesPage.closeAddDialog({discard: false});
            expect(await favoritesPage.getAddDialogNameValue()).toBe('Unsaved favorite');
            // Confirm discarding only this form.
            await favoritesPage.closeAddDialog();

            // Verify no favorite was added
            const finalCount = await TestSetupHelper.countFavorites(dbManager, user.id);
            expect(finalCount).toBe(initialCount);
        });
    });

    test.describe('Add Favorite Point - Place Search', () => {
        const mockPlanSearch = async (page) => {
            await page.route('**/api/v1/trip-planning/searches**', async (route) => {
                await route.fulfill({
                    status: 200,
                    contentType: 'application/json',
                    body: JSON.stringify([
                            {
                                sourceType: 'favorite-point',
                                title: 'Existing Saved Favorite',
                                subtitle: 'Already saved',
                                latitude: 50.44,
                                longitude: 30.52,
                                favoriteId: 123,
                                favoriteType: 'point'
                            },
                            {
                                sourceType: 'external-search',
                                title: 'Central Library',
                                subtitle: 'Kyiv, Ukraine, Photon',
                                latitude: 50.4501,
                                longitude: 30.5234,
                                providerName: 'Photon'
                            }
                        ]
                    )
                });
            });
        };

        test('should add favorite point from place search', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            await mockPlanSearch(page);
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});
            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            await favoritesPage.searchPlaceToAdd('Central');

            await expect.poll(() => favoritesPage.isPlaceSearchResultVisible('Existing Saved Favorite')).toBe(false);
            await favoritesPage.waitForPlaceSearchResult('Central Library');

            await favoritesPage.selectPlaceSearchResult('Central Library');
            await expect.poll(() => favoritesPage.getAddDialogNameValue()).toBe('Central Library');

            const saved = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/v1/favorites/points');
            await favoritesPage.submitAddDialog();
            expect((await saved).ok()).toBe(true);

            await expect.poll(
                () => TestSetupHelper.countFavorites(dbManager, user.id),
                {timeout: 30000}
            ).toBe(initialCount + 1);

            await expect(page.locator('.favorites-table')).toContainText('Central Library', {timeout: 20000});
        });

        test('should add searched favorite to pending list in bulk mode', async ({
                                                                                     page,
                                                                                     isolatedUsers,
                                                                                     dbManager,
                                                                                     mapMode
                                                                                 }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            await mockPlanSearch(page);
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});
            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            await favoritesPage.toggleBulkMode();
            await favoritesPage.searchPlaceToAdd('Central');
            await favoritesPage.selectPlaceSearchResult('Central Library');
            await expect.poll(() => favoritesPage.getAddDialogNameValue()).toBe('Central Library');

            await favoritesPage.submitAddDialog();

            await expect.poll(() => TestSetupHelper.countFavorites(dbManager, user.id)).toBe(initialCount);
            await expect.poll(() => favoritesPage.isSavePendingButtonVisible()).toBe(true);
            await expect.poll(() => favoritesPage.getPendingCount()).toBe(1);
            await expect.poll(() => favoritesPage.getPendingItemName(0)).toContain('Central Library');
        });
    });

    test.describe('Add Favorite Area - Immediate Save Mode', () => {
        test('should add favorite area via rectangle drawing', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id, 'AREA');

            // Add favorite area
            await favoritesPage.addFavoriteAreaWorkflow(200, 200, 400, 350, 'Test Favorite Area');

            // Wait for timeline regeneration

            // Verify success toast

            // Verify database
            await expect.poll(
                () => TestSetupHelper.countFavorites(dbManager, user.id, 'AREA'),
                {timeout: 30000}
            ).toBe(initialCount + 1);

            // Verify area appears on map
            await expect.poll(
                () => favoritesPage.countFavoriteAreas(),
                {timeout: 20000}
            ).toBeGreaterThan(0);
        });

        test('should cancel rectangle drawing with Escape key', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Start drawing mode
            await favoritesPage.rightClickOnMap(300, 300);
            await favoritesPage.waitForMapContextMenu();
            await favoritesPage.clickContextMenuItem('Add an area to Favorites');

            // Cancel with Escape
            await favoritesPage.cancelDrawing();

            // Verify no dialog appears
            const dialogVisible = await page.locator('.p-dialog').isVisible().catch(() => false);
            expect(dialogVisible).toBe(false);
        });
    });

    test.describe('Polygon favorite areas', () => {
        const startPolygon = async (page, favoritesPage) => {
            await favoritesPage.rightClickOnMap(100, 200);
            await favoritesPage.waitForMapContextMenu();
            await favoritesPage.clickContextMenuItem('Add an area to Favorites');
            await page.getByRole('button', {name:'Polygon',exact:true}).click();
            const host = favoritesPage.mapHarness.getMapHostLocator({mapId:'favorites-map'});
            const box = await host.boundingBox();
            const vertices = [[0.18,0.45],[0.42,0.45],[0.42,0.65],[0.30,0.65],[0.30,0.85],[0.18,0.85]];
            for (const [x,y] of vertices) await page.mouse.click(box.x+box.width*x,box.y+box.height*y);
            await expect(page.locator('.gp-area-vertex')).toHaveCount(6);
            return box;
        };
        const readShape = async (dbManager,user) => {
            const result = await dbManager.client.query(
                "SELECT id, name, ST_AsGeoJSON(geometry)::json AS geometry FROM favorite_locations WHERE user_id=$1 AND type='AREA' ORDER BY id",[user.id]);
            return result.rows;
        };
        const renderedRings = async (page,mapMode) => page.evaluate((mode) => {
            const map=window.__GP_E2E_MAPS['favorites-map'];
            if(mode==='VECTOR') return Object.values(map.getStyle().sources)
                .flatMap(source => source.data?.features || []).filter(f=>f.geometry?.type==='Polygon').map(f=>f.geometry.coordinates[0]);
            const rings=[];
            map.eachLayer(layer=>{
                if(layer.toGeoJSON) {
                    const feature=layer.toGeoJSON(15);
                    if(feature.geometry?.type==='Polygon') rings.push(feature.geometry.coordinates[0]);
                }
            });
            return rings;
        },mapMode);

        test('should draw, refine, persist and reload a concave polygon', async ({page,isolatedUsers,dbManager,mapMode}) => {
            const {favoritesPage,user}=await TestSetupHelper.loginAndNavigateToFavoritesPage(page,dbManager,createManagedUser(isolatedUsers),{mapMode});
            await startPolygon(page,favoritesPage);
            const second=page.locator('.gp-area-vertex').nth(1), bounds=await second.boundingBox();
            await page.mouse.move(bounds.x+bounds.width/2,bounds.y+bounds.height/2);
            await page.mouse.down(); await page.mouse.move(bounds.x-20,bounds.y+12,{steps:8}); await page.mouse.up();
            await expect.poll(async()=> (await second.boundingBox()).x).toBeLessThan(bounds.x-10);
            await expect(page.locator('.gp-area-vertex')).toHaveCount(6);
            await page.getByRole('button',{name:'Finish shape',exact:true}).click();
            const request=page.waitForRequest(r=>r.url().endsWith('/favorites/areas') && r.method()==='POST');
            await favoritesPage.fillAddDialog('Concave polygon');
            const savedResponse = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/v1/favorites/areas');
            await favoritesPage.submitAddDialog();
            expect((await savedResponse).ok()).toBe(true);
            const payload=(await request).postDataJSON();
            expect(payload.geometry.coordinates[0]).toHaveLength(7);
            expect(payload.northEastLat).toBeUndefined();
            await expect.poll(async()=> (await readShape(dbManager,user)).length,{timeout:30000}).toBe(1);
            await page.reload(); await favoritesPage.waitForPageLoad();
            const saved=(await readShape(dbManager,user))[0];
            for(let i=0;i<7;i++) for(let axis=0;axis<2;axis++) expect(saved.geometry.coordinates[0][i][axis]).toBeCloseTo(payload.geometry.coordinates[0][i][axis],7);
            await expect.poll(async()=> (await renderedRings(page,mapMode)).some(r=>r.length===7),{timeout:15000}).toBe(true);
            const rings=await renderedRings(page,mapMode);
            const rendered=rings.find(r=>r.length===7);
            for(let i=0;i<7;i++) for(let axis=0;axis<2;axis++) expect(rendered[i][axis]).toBeCloseTo(payload.geometry.coordinates[0][i][axis],7);

            await favoritesPage.clickEditInTable(0);
            await favoritesPage.waitForEditAreaMapReady();
            await page.getByRole('button',{name:'Adjust vertices',exact:true}).click();
            await expect(page.locator('.gp-area-vertex')).toHaveCount(6);
            await expect(page.getByRole('button',{name:'Polygon',exact:true})).toHaveCount(0);
            const toolbar=await page.locator('.area-drawing-controls').boundingBox();
            const mapBox=await page.locator('#edit-area-map').boundingBox();
            expect(toolbar.y+toolbar.height).toBeLessThanOrEqual(mapBox.y);
            await page.mouse.click(mapBox.x+mapBox.width*0.9,mapBox.y+mapBox.height*0.9);
            await expect(page.locator('.gp-area-vertex')).toHaveCount(6);
            await page.locator('.gp-area-vertex').nth(3).focus();
            await page.keyboard.press('Shift+ArrowLeft');
            await page.getByRole('button',{name:'Done',exact:true}).click();
            const update=page.waitForResponse(r=>r.url().endsWith('/favorites/'+saved.id) && r.request().method()==='PUT');
            await favoritesPage.submitEditDialog();
            const response=await update;
            expect(response.ok()).toBe(true);
            expect((await response.json()).jobId).toBeTruthy();
            const updated=(await readShape(dbManager,user))[0];
            expect(updated.geometry.coordinates[0][3][0]).not.toBe(saved.geometry.coordinates[0][3][0]);
            // An interior corner moved: the envelope stays the same.
            expect(Math.max(...updated.geometry.coordinates[0].map(c=>c[0]))).toBe(Math.max(...saved.geometry.coordinates[0].map(c=>c[0])));
        });

        test('should refine a rectangle by dragging an edge', async ({page,isolatedUsers,dbManager,mapMode}) => {
            const {favoritesPage,user}=await TestSetupHelper.loginAndNavigateToFavoritesPage(page,dbManager,createManagedUser(isolatedUsers),{mapMode});
            const id=await TestSetupHelper.createFavoriteArea(dbManager,user.id,{
                name:'Rectangle to refine',southWestLat:50.4,southWestLon:30.4,northEastLat:50.5,northEastLon:30.6
            });
            await page.reload(); await favoritesPage.waitForPageLoad();
            await favoritesPage.clickEditInTable(0); await favoritesPage.waitForEditAreaMapReady();
            await page.getByRole('button',{name:'Adjust vertices',exact:true}).click();
            await expect(page.locator('.gp-area-vertex')).toHaveCount(4);
            await expect(page.locator('.gp-area-midpoint')).toHaveCount(0);
            const mapHost = favoritesPage.mapHarness.getMapHostLocator({mapId: 'edit-area-map'});
            const dragFirstEdge=async()=>{
                await mapHost.scrollIntoViewIfNeeded();
                const a=await page.locator('.gp-area-vertex').nth(0).boundingBox();
                const b=await page.locator('.gp-area-vertex').nth(1).boundingBox();
                const x=(a.x+a.width/2+b.x+b.width/2)/2;
                const y=(a.y+a.height/2+b.y+b.height/2)/2;
                await page.mouse.move(x,y);
                await page.mouse.down();
                await page.mouse.move(x,y+20,{steps:8});
                await page.mouse.up();
            };
            await dragFirstEdge();
            await expect(page.locator('.gp-area-vertex')).toHaveCount(5);
            await expect(page.locator('.gp-area-midpoint')).toHaveCount(0);
            await page.locator('.area-drawing-controls').getByRole('button',{name:'Cancel',exact:true}).click();
            await expect(page.locator('.gp-area-midpoint')).toHaveCount(0);
            expect((await readShape(dbManager,user))[0].geometry.coordinates[0]).toHaveLength(5);
            await page.getByRole('button',{name:'Adjust vertices',exact:true}).click();
            await expect(page.locator('.gp-area-vertex')).toHaveCount(4);
            await dragFirstEdge();
            await expect(page.locator('.gp-area-vertex')).toHaveCount(5);
            await page.locator('.gp-area-vertex').nth(1).focus();
            await page.keyboard.press('Shift+ArrowDown');
            await page.getByRole('button',{name:'Done',exact:true}).click();
            const update=page.waitForResponse(r=>r.url().endsWith('/favorites/'+id) && r.request().method()==='PUT');
            await favoritesPage.submitEditDialog();
            expect((await update).ok()).toBe(true);
            const saved=(await readShape(dbManager,user))[0].geometry.coordinates[0];
            expect(saved).toHaveLength(6);
            expect(saved[1][1]).not.toBe(50.4);
            expect(saved[0]).toEqual(saved.at(-1));
            await page.reload(); await favoritesPage.waitForPageLoad();
            await favoritesPage.clickEditInTable(0); await favoritesPage.waitForEditAreaMapReady();
            await page.getByRole('button',{name:'Adjust vertices',exact:true}).click();
            await expect(page.locator('.gp-area-vertex')).toHaveCount(5);
            await expect(page.locator('.gp-area-midpoint')).toHaveCount(0);
        });

        test('should keep invalid polygon drafts, undo points and cancel without saving', async ({page,isolatedUsers,dbManager,mapMode}) => {
            const {favoritesPage,user}=await TestSetupHelper.loginAndNavigateToFavoritesPage(page,dbManager,createManagedUser(isolatedUsers),{mapMode});
            await startPolygon(page,favoritesPage);
            const first=page.locator('.gp-area-vertex').first();
            await first.focus();
            await page.keyboard.press('ArrowRight');
            await expect(page.locator('.gp-area-vertex')).toHaveCount(6);
            await page.getByRole('button',{name:'Undo last point',exact:true}).click();
            await expect(page.locator('.gp-area-vertex')).toHaveCount(5);
            for (let i=0;i<5;i++) await page.getByRole('button',{name:'Undo last point',exact:true}).click();
            const box=await favoritesPage.mapHarness.getMapHostLocator({mapId:'favorites-map'}).boundingBox();
            for (const [x,y] of [[0.18,0.45],[0.42,0.8],[0.18,0.8],[0.42,0.45]]) {
                await page.mouse.click(box.x+box.width*x,box.y+box.height*y);
            }
            await page.getByRole('button',{name:'Finish shape',exact:true}).click();
            await expect(page.locator('.area-drawing-controls [role="alert"]')).toContainText('Edges must not cross');
            await expect(page.locator('.gp-area-vertex')).toHaveCount(4);
            await page.keyboard.press('Escape');
            await expect(page.locator('.area-drawing-controls')).toHaveCount(0);
            await expect(page.locator('.gp-area-vertex')).toHaveCount(0);
            expect(await readShape(dbManager,user)).toEqual([]);
            const restored=await page.evaluate(()=>{
                const map=window.__GP_E2E_MAPS['favorites-map'];
                return map.dragging?.enabled() ?? map.dragPan.isEnabled();
            });
            expect(restored).toBe(true);
        });

        test('should keep the outline fixed over the toolbar and finish by clicking the last corner', async ({page,isolatedUsers,dbManager,mapMode}) => {
            const {favoritesPage,user}=await TestSetupHelper.loginAndNavigateToFavoritesPage(page,dbManager,createManagedUser(isolatedUsers),{mapMode});
            await startPolygon(page,favoritesPage);
            await page.getByRole('button',{name:'Finish shape',exact:true}).hover();
            const lines=await page.evaluate(async mode=>{
                const map=window.__GP_E2E_MAPS['favorites-map'];
                if (mode === 'VECTOR') {
                    const sources = Object.keys(map.getStyle().sources).filter(id => id.startsWith('gp-rect-preview-'));
                    const data = await Promise.all(sources.map(id => map.getSource(id).getData()));
                    return data.flatMap(source => source.features.map(feature => feature.geometry.coordinates));
                }
                const segments=[];
                map.eachLayer(layer=>{
                    const geometry=layer.toGeoJSON?.(15)?.geometry;
                    if(geometry?.type==='MultiLineString') segments.push(...geometry.coordinates);
                    else if(geometry?.type==='LineString') segments.push(geometry.coordinates);
                });
                return segments;
            },mapMode);
            expect(lines).toHaveLength(1);
            expect(lines[0]).toHaveLength(6);
            expect(lines[0][0]).not.toEqual(lines[0].at(-1));
            await page.locator('.gp-area-vertex').last().click();
            await favoritesPage.waitForAddDialog();
            await expect(page.locator('.area-drawing-controls')).toHaveCount(0);
            await favoritesPage.closeAddDialog();
            expect(await readShape(dbManager,user)).toEqual([]);
        });

        test('should retain a polygon and its name when saving fails', async ({page,isolatedUsers,dbManager,mapMode}) => {
            const {favoritesPage,user}=await TestSetupHelper.loginAndNavigateToFavoritesPage(page,dbManager,createManagedUser(isolatedUsers),{mapMode});
            await startPolygon(page,favoritesPage);
            await page.getByRole('button',{name:'Finish shape',exact:true}).click();
            await page.route('**/api/v1/favorites/areas',route=>route.fulfill({status:400,contentType:'application/json',body:JSON.stringify({title:'Invalid area',detail:'Rejected polygon'})}));
            const failed=page.waitForResponse(r=>r.url().endsWith('/favorites/areas') && r.request().method()==='POST');
            await favoritesPage.fillAddDialog('Retained polygon');
            await favoritesPage.submitAddDialog();
            expect((await failed).status()).toBe(400);
            await expect(page.locator('.p-dialog:visible input').first()).toHaveValue('Retained polygon');
            expect(await readShape(dbManager,user)).toEqual([]);
            await page.unroute('**/api/v1/favorites/areas');
        });

        test('should save polygon additions and edits in one atomic bulk request', async ({page,isolatedUsers,dbManager,mapMode}) => {
            const {favoritesPage,user}=await TestSetupHelper.loginAndNavigateToFavoritesPage(page,dbManager,createManagedUser(isolatedUsers),{mapMode});
            await favoritesPage.toggleBulkMode();
            await startPolygon(page,favoritesPage);
            await page.getByRole('button',{name:'Finish shape',exact:true}).click();
            await favoritesPage.fillAddDialog('Pending polygon'); await favoritesPage.submitAddDialog();
            expect(await readShape(dbManager,user)).toEqual([]);
            await expect.poll(async()=> (await renderedRings(page,mapMode)).some(r=>r.length===7)).toBe(true);
            const save=page.waitForRequest(r=>r.url().endsWith('/favorites/bulk-apply') && r.method()==='POST');
            await favoritesPage.clickSavePending();
            await favoritesPage.confirmBulkSave();
            const payload=(await save).postDataJSON();
            expect(payload.areas[0].geometry.coordinates[0]).toHaveLength(7);
            expect(payload.areas[0].northEastLat).toBeUndefined();
            await expect.poll(async()=> (await readShape(dbManager,user)).length,{timeout:30000}).toBe(1);
        });
    });

    test.describe('Bulk Add Mode', () => {
        test('should enable and disable bulk mode', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Verify bulk mode is off
            await expect.poll(() => favoritesPage.isBulkModeEnabled()).toBe(false);

            // Enable bulk mode
            await favoritesPage.toggleBulkMode();

            // Verify bulk mode is on
            await expect.poll(() => favoritesPage.isBulkModeEnabled()).toBe(true);

            // Verify toast message
            await favoritesPage.waitForSuccessToast();

            // Disable bulk mode
            await favoritesPage.toggleBulkMode();

            // Verify bulk mode is off again
            await expect.poll(() => favoritesPage.isBulkModeEnabled()).toBe(false);
        });

        test('should add favorites to pending list in bulk mode', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            // Enable bulk mode
            await favoritesPage.toggleBulkMode();

            // Add first favorite to pending
            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Pending Favorite 1');

            // Verify it was added to pending (not saved immediately)
            const dbCount = await TestSetupHelper.countFavorites(dbManager, user.id);
            expect(dbCount).toBe(initialCount); // No database change yet

            // Verify pending count
            await expect.poll(() => favoritesPage.isSavePendingButtonVisible()).toBe(true);
            const pendingCount = await favoritesPage.getPendingCount();
            expect(pendingCount).toBe(1);

            // Add second favorite to pending
            await favoritesPage.addFavoritePointInBulkMode(350, 350, 'Pending Favorite 2');

            // Verify pending count increased
            const newPendingCount = await favoritesPage.getPendingCount();
            expect(newPendingCount).toBe(2);

            // Verify still no database change
            const dbCountAfter = await TestSetupHelper.countFavorites(dbManager, user.id);
            expect(dbCountAfter).toBe(initialCount);
        });

        test('should display pending favorites on map', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Enable bulk mode
            await favoritesPage.toggleBulkMode();

            // Add pending favorites
            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Pending 1');

            // Verify pending marker appears on map
            await expect.poll(() => favoritesPage.countPendingMarkers()).toBe(1);
        });

        test('should explicitly drop an update before queued removal and preserve saved data on discard', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage, user} = await TestSetupHelper.loginAndNavigateToFavoritesPage(
                page, dbManager, createManagedUser(isolatedUsers), {mapMode});
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Queued Point', city: 'Kyiv', country: 'Ukraine', latitude: 50.45, longitude: 30.52
            });
            await page.reload();
            await favoritesPage.waitForPageLoad();
            await favoritesPage.toggleBulkMode();
            const mutations = [];
            page.on('request', request => {
                if (request.url().includes('/api/v1/favorites') && ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method())) {
                    mutations.push(request.url());
                }
            });
            await favoritesPage.clickEditInTable(0);
            await favoritesPage.fillEditDialog('Queued Edit');
            await favoritesPage.submitEditDialog();
            await expect(page.locator('.favorites-table')).toContainText('Queued Edit');
            await favoritesPage.clickDeleteInTable(0);
            await favoritesPage.confirmDialog();
            await expect(page.locator('.p-confirmdialog')).toContainText('Drop the pending details update');
            await favoritesPage.confirmDialog();
            await expect(page.locator('.pending-panel')).toContainText('Deletion');
            await expect.poll(() => TestSetupHelper.countFavorites(dbManager, user.id)).toBe(1);
            await page.locator('.pending-panel').getByRole('button', {name: 'Remove from pending', exact: true}).click();
            await expect(page.locator('.favorites-table')).toContainText('Queued Point');
            await expect(page.locator('.pending-panel')).toHaveCount(0);
            await favoritesPage.clickEditInTable(0);
            await favoritesPage.fillEditDialog('Queued Edit');
            await favoritesPage.submitEditDialog();
            await expect(page.locator('.favorites-table')).toContainText('Queued Edit');
            await page.locator('.pending-panel').getByRole('button', {name: 'Discard all', exact: true}).click();
            await favoritesPage.confirmDialog();
            await expect(page.locator('.favorites-table')).toContainText('Queued Point');
            await expect(page.locator('.pending-panel')).toHaveCount(0);
            expect(mutations).toEqual([]);
        });

        test('should keep pending deletions and require review before retry when Apply all fails', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage, user} = await TestSetupHelper.loginAndNavigateToFavoritesPage(
                page, dbManager, createManagedUser(isolatedUsers), {mapMode});
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Keep on failure', latitude: 50.45, longitude: 30.52
            });
            await page.reload();
            await favoritesPage.waitForPageLoad();
            await favoritesPage.toggleBulkMode();
            await favoritesPage.clickDeleteInTable(0);
            await favoritesPage.confirmDialog();
            let batch;
            await page.route('**/api/v1/favorites/bulk-apply', route => {
                batch = route.request().postDataJSON();
                return route.fulfill({status: 400, contentType: 'application/problem+json',
                    body: JSON.stringify({title: 'Invalid favorite', detail: 'Batch rejected', status: 400})});
            });
            await favoritesPage.clickSavePending();
            await favoritesPage.confirmBulkSave();
            await expect.poll(() => batch?.deleteIds?.length).toBe(1);
            await expect(page.locator('.pending-panel')).toContainText('Keep on failure');
            await expect(page.locator('.pending-panel')).toContainText('Deletion');
            await expect(page.locator('.save-pending-button')).toBeDisabled();
            await expect.poll(() => favoritesPage.isBulkModeEnabled()).toBe(true);
            await expect.poll(() => TestSetupHelper.countFavorites(dbManager, user.id)).toBe(1);
            await favoritesPage.cancelBulkSave();
            await page.locator('.pending-panel').getByRole('button', {name: 'Reload for review', exact: true}).click();
            await expect(page.locator('.save-pending-button')).toBeEnabled();
            await expect(page.locator('.pending-panel')).toContainText('Keep on failure');
            await page.unroute('**/api/v1/favorites/bulk-apply');
            await favoritesPage.bulkSaveWorkflow();
            await expect.poll(() => TestSetupHelper.countFavorites(dbManager, user.id)).toBe(0);
        });

        test('should save all pending favorites', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            // Enable bulk mode and add pending favorites
            await favoritesPage.toggleBulkMode();

            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Pending 1');
            await favoritesPage.addFavoritePointInBulkMode(350, 350, 'Pending 2');

            // Save all pending
            await favoritesPage.bulkSaveWorkflow();

            // Verify database
            await expect.poll(
                () => TestSetupHelper.countFavorites(dbManager, user.id),
                {timeout: 30000}
            ).toBe(initialCount + 2);

            // Verify pending list is cleared
            await expect.poll(() => favoritesPage.isSavePendingButtonVisible()).toBe(false);

            // Verify bulk mode is disabled after save
            await expect.poll(() => favoritesPage.isBulkModeEnabled()).toBe(false);
        });

        test('should show bulk save confirmation dialog with counts', async ({
                                                                                 page,
                                                                                 isolatedUsers,
                                                                                 dbManager,
                                                                                 mapMode
                                                                             }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Enable bulk mode
            await favoritesPage.toggleBulkMode();

            // Add 2 points and 1 area
            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Point 1');
            await favoritesPage.addFavoritePointInBulkMode(350, 350, 'Point 2');

            // Start area drawing
            await favoritesPage.rightClickOnMap(200, 200);
            await favoritesPage.waitForMapContextMenu();
            await favoritesPage.clickContextMenuItem('Add an area to Favorites');
            await favoritesPage.drawRectangle(200, 200, 400, 350);
            await favoritesPage.fillAddDialog('Area 1');
            await favoritesPage.submitAddDialog();
            await favoritesPage.waitForPendingCount(3);

            // Click save pending
            await favoritesPage.clickSavePending();
            await favoritesPage.waitForBulkSaveDialog();

            // Verify counts in dialog
            const counts = await favoritesPage.getBulkSaveDialogCounts();
            expect(counts.points).toBe(2);
            expect(counts.areas).toBe(1);

            // Cancel dialog
            await favoritesPage.cancelBulkSave();
        });

        test('should remove individual pending favorite', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Enable bulk mode and add pending favorites
            await favoritesPage.toggleBulkMode();

            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Keep This');
            await favoritesPage.addFavoritePointInBulkMode(350, 350, 'Remove This');

            // Verify 2 pending
            await expect.poll(() => favoritesPage.getPendingCount()).toBe(2);

            // Remove second pending item
            await favoritesPage.removePendingItem(1);

            // Verify count decreased
            await expect.poll(() => favoritesPage.getPendingCount()).toBe(1);
        });

        test('should clear all pending favorites', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Enable bulk mode and add pending favorites
            await favoritesPage.toggleBulkMode();

            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Pending 1');
            await favoritesPage.addFavoritePointInBulkMode(350, 350, 'Pending 2');

            // Clear all pending
            await favoritesPage.clickClearPending();
            await favoritesPage.confirmDialog();

            // Verify pending list is cleared
            await expect.poll(() => favoritesPage.isSavePendingButtonVisible()).toBe(false);

            // Verify toast message
            await favoritesPage.waitForInfoToast();
        });

        test('should warn when leaving page with unsaved pending favorites', async ({
                                                                                        page,
                                                                                        isolatedUsers,
                                                                                        dbManager,
                                                                                        mapMode
                                                                                    }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Enable bulk mode and add pending favorite
            await favoritesPage.toggleBulkMode();

            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Pending');

            // Try to navigate away by clicking Timeline in navigation menu
            // This triggers Vue Router navigation which will show the guard confirmation
            await favoritesPage.clickNavigationLink('Timeline');

            // Wait for confirmation dialog
            await favoritesPage.waitForConfirmDialog();

            // Verify confirmation dialog shows correct message
            await expect(page.locator('.p-confirmdialog')).toContainText(/You have 1 unsaved changes?\. Leaving will discard them\./);

            // Reject navigation
            await favoritesPage.rejectDialog();

            // Wait a bit for navigation to be cancelled

            // Verify still on favorites page
            await expect.poll(() => favoritesPage.isOnFavoritesPage()).toBe(true);
        });
    });

    test.describe('Edit Favorite', () => {
        test('should edit favorite point metadata without timeline regeneration', async ({
                                                                                             page,
                                                                                             isolatedUsers,
                                                                                             dbManager,
                                                                                             mapMode
                                                                                         }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite point
            const favoriteId = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Original Name',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Edit only the name (metadata change, no geometry change)
            const newName = 'Updated Name';
            await favoritesPage.editFavoriteWorkflow(0, newName);

            // Verify database - name should be updated
            const favorite = await TestSetupHelper.getFavoriteById(dbManager, favoriteId);
            expect(favorite.name).toBe(newName);
            expect(favorite.latitude).toBeCloseTo(40.7128, 4);
            expect(favorite.longitude).toBeCloseTo(-74.0060, 4);

            // Reload page to verify persistence
            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Verify table shows updated name
            const rowData = await favoritesPage.getTableRowData(0);
            expect(rowData.name).toContain(newName);
        });

        test('should edit favorite area metadata without timeline regeneration', async ({
                                                                                            page,
                                                                                            isolatedUsers,
                                                                                            dbManager,
                                                                                            mapMode
                                                                                        }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite area
            const favoriteId = await TestSetupHelper.createFavoriteArea(dbManager, user.id, {
                name: 'Original Area',
                city: 'Boston',
                country: 'USA',
                southWestLat: 42.0,
                southWestLon: -71.5,
                northEastLat: 42.5,
                northEastLon: -71.0
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Edit only the name (metadata change, no geometry change)
            await favoritesPage.clickEditInTable(0);
            await favoritesPage.waitForEditDialog();

            const input = page.locator('.p-dialog input[placeholder*="name"]');
            await input.clear();
            await input.fill('Updated Area Name');
            const saved = page.waitForResponse(r => r.request().method() === 'PUT' && /\/api\/v1\/favorites\/\d+$/.test(new URL(r.url()).pathname));
            await favoritesPage.submitEditDialog();
            expect((await saved).ok()).toBe(true);

            // Should NOT show timeline regeneration modal for metadata-only changes
            await favoritesPage.waitForSuccessToast();

            // Verify database - name should be updated, geometry unchanged
            const result = await dbManager.client.query(`
                SELECT id,
                       name,
                       ST_YMin(geometry) as south_lat,
                       ST_XMin(geometry) as west_lon,
                       ST_YMax(geometry) as north_lat,
                       ST_XMax(geometry) as east_lon
                FROM favorite_locations
                WHERE id = $1
            `, [favoriteId]);

            const favorite = result.rows[0];
            expect(favorite.name).toBe('Updated Area Name');
            expect(parseFloat(favorite.south_lat)).toBeCloseTo(42.0, 4);
            expect(parseFloat(favorite.west_lon)).toBeCloseTo(-71.5, 4);
            expect(parseFloat(favorite.north_lat)).toBeCloseTo(42.5, 4);
            expect(parseFloat(favorite.east_lon)).toBeCloseTo(-71.0, 4);
        });

        test('should edit favorite area with redraw and trigger timeline regeneration', async ({
                                                                                                   page,
                                                                                                   isolatedUsers,
                                                                                                   dbManager,
                                                                                                   mapMode
                                                                                               }) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite area
            const favoriteId = await TestSetupHelper.createFavoriteArea(dbManager, user.id, {
                name: 'Area to Redraw',
                city: 'Boston',
                country: 'USA',
                southWestLat: 42.0,
                southWestLon: -71.5,
                northEastLat: 42.5,
                northEastLon: -71.0
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Open edit dialog
            await favoritesPage.clickEditInTable(0);
            await favoritesPage.waitForEditDialog();

            // Wait for edit map to appear and be ready
            await page.waitForSelector('#edit-area-map[data-testid="map-host-raster"], #edit-area-map[data-testid="map-host-vector"]', {
                state: 'attached',
                timeout: 5000
            });
            await favoritesPage.waitForEditAreaMapReady();
            const originalBoundsText = await favoritesPage.getEditAreaBoundsText();

            // Click "Redraw area" button after the map is ready; earlier clicks are intentionally ignored.
            const redrawButton = page.locator('.p-dialog button:has-text("Redraw")');
            await expect(redrawButton).toBeEnabled({timeout: 10000});
            await redrawButton.click();

            // Draw new rectangle on the edit dialog map with smaller coordinates
            // Dialog map is smaller, so use coordinates closer to top-left
            await favoritesPage.drawRectangle(50, 50, 200, 150, 'edit-area-map');
            await favoritesPage.waitForEditAreaBoundsToChange(originalBoundsText);

            const update = page.waitForResponse(response =>
                response.url().endsWith(`/favorites/${favoriteId}`) && response.request().method() === 'PUT');
            await favoritesPage.submitEditDialog();

            const response = await update;
            expect(response.ok()).toBe(true);
            expect((await response.json()).jobId).toBeTruthy();

            await expect.poll(async () => {
                const result = await dbManager.client.query(`
                    SELECT id,
                           name,
                           ST_YMin(geometry) as south_lat,
                           ST_XMin(geometry) as west_lon,
                           ST_YMax(geometry) as north_lat,
                           ST_XMax(geometry) as east_lon
                    FROM favorite_locations
                    WHERE id = $1
                `, [favoriteId]);

                const favorite = result.rows[0];
                const southLat = parseFloat(favorite.south_lat);
                const westLon = parseFloat(favorite.west_lon);
                const northLat = parseFloat(favorite.north_lat);
                const eastLon = parseFloat(favorite.east_lon);

                if (favorite.name !== 'Area to Redraw') {
                    return false;
                }

                return (
                    southLat !== 42.0 ||
                    westLon !== -71.5 ||
                    northLat !== 42.5 ||
                    eastLon !== -71.0
                );
            }, {timeout: 30000}).toBe(true);

            const finalAreaResult = await dbManager.client.query(`
                SELECT ST_YMin(geometry) as south_lat,
                       ST_YMax(geometry) as north_lat
                FROM favorite_locations
                WHERE id = $1
            `, [favoriteId]);

            const southLat = parseFloat(finalAreaResult.rows[0].south_lat);
            const northLat = parseFloat(finalAreaResult.rows[0].north_lat);
            expect(southLat).toBeGreaterThan(40);
            expect(southLat).toBeLessThan(45);
            expect(northLat).toBeGreaterThan(southLat); // North should be greater than south
        });

        test('should edit favorite from map context menu', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite
            const favoriteId = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Map Edit Test',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Right-click on marker
            await favoritesPage.rightClickFavoriteMarker(0);
            await favoritesPage.waitForMapContextMenu();

            // Click Edit
            await favoritesPage.clickContextMenuItem('Edit');

            // Fill and submit edit dialog
            const newName = 'Edited via Map';
            await favoritesPage.fillEditDialog(newName);
            await favoritesPage.submitEditDialog();

            // Wait for success toast
            await favoritesPage.waitForSuccessToast();

            // Verify database - name should be updated
            const favorite = await TestSetupHelper.getFavoriteById(dbManager, favoriteId);
            expect(favorite.name).toBe(newName);
        });
    });

    test.describe('Delete Favorite', () => {
        test('should delete favorite from table', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite
            const favoriteId = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'To Delete',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            // Delete the favorite
            await favoritesPage.deleteFavoriteWorkflow(0);

            // Verify database
            await expect.poll(
                () => TestSetupHelper.countFavorites(dbManager, user.id),
                {timeout: 30000}
            ).toBe(initialCount - 1);

            await expect.poll(
                () => TestSetupHelper.getFavoriteById(dbManager, favoriteId),
                {timeout: 30000}
            ).toBeNull();

            // Verify table is empty
            await expect.poll(
                () => favoritesPage.isTableEmpty(),
                {timeout: 20000}
            ).toBe(true);
        });

        test('should cancel delete confirmation', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Do Not Delete',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            const initialCount = await TestSetupHelper.countFavorites(dbManager, user.id);

            // Try to delete but cancel
            await favoritesPage.clickDeleteInTable(0);
            await favoritesPage.rejectDialog();

            // Verify not deleted
            const finalCount = await TestSetupHelper.countFavorites(dbManager, user.id);
            expect(finalCount).toBe(initialCount);
        });

        test('should delete favorite from map context menu', async ({page, isolatedUsers, dbManager, mapMode}) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite
            const favoriteId = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Delete via Map',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Right-click on marker and delete
            await favoritesPage.rightClickFavoriteMarker(0);
            await favoritesPage.waitForMapContextMenu();
            await favoritesPage.clickContextMenuItem('Delete');

            const deleted = page.waitForResponse(r => r.request().method() === 'DELETE' && /\/api\/v1\/favorites\/\d+$/.test(new URL(r.url()).pathname));
            await favoritesPage.confirmDialog();
            expect((await deleted).ok()).toBe(true);
            await expect(page.locator(favoritesPage.selectors.favoriteMarker)).toHaveCount(0);

            // Verify database
            const favorite = await TestSetupHelper.getFavoriteById(dbManager, favoriteId);
            expect(favorite).toBeNull();
        });
    });

    test.describe('Filters', () => {
        test('should filter by type', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create mixed favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 2, 1);

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Filter by POINT
            await favoritesPage.selectTypeFilter('POINT');

            // Verify only points are shown
            await expect.poll(() => favoritesPage.getTableRowCount()).toBe(2);

            // Filter by AREA
            await favoritesPage.selectTypeFilter('AREA');

            // Verify only areas are shown
            await expect.poll(() => favoritesPage.getTableRowCount()).toBe(1);

            // Show all
            await favoritesPage.selectTypeFilter(null);

            // Verify all are shown
            await expect.poll(() => favoritesPage.getTableRowCount()).toBe(3);
        });

        test('should search by name', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites with unique names
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Coffee Shop',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Home Sweet Home',
                city: 'Boston',
                country: 'USA',
                latitude: 42.3601,
                longitude: -71.0589
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Search for "Coffee"
            await favoritesPage.fillSearchInput('Coffee');

            // Verify only matching favorite is shown
            await expect.poll(() => favoritesPage.getTableRowCount()).toBe(1);

            const rowData = await favoritesPage.getTableRowData(0);
            expect(rowData.name).toContain('Coffee');
        });

        test('should search by city', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites with different cities
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Favorite 1',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Favorite 2',
                city: 'Boston',
                country: 'USA',
                latitude: 42.3601,
                longitude: -71.0589
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Search for "Boston"
            await favoritesPage.fillSearchInput('Boston');

            // Verify only Boston favorite is shown
            await expect.poll(() => favoritesPage.getTableRowCount()).toBe(1);
        });

        test('should clear filters', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 2, 1);

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Apply filters
            await favoritesPage.selectTypeFilter('POINT');
            await favoritesPage.fillSearchInput('Test');

            // Verify clear button is enabled
            await expect.poll(() => favoritesPage.isClearFiltersButtonEnabled()).toBe(true);

            // Clear filters
            await favoritesPage.clearFilters();

            // Verify all favorites are shown
            await expect.poll(() => favoritesPage.getTableRowCount()).toBe(3);

            // Verify clear button is disabled
            await expect.poll(() => favoritesPage.isClearFiltersButtonEnabled()).toBe(false);
        });
    });

    test.describe('Bulk Operations', () => {
        test('should select multiple rows', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create multiple favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 3, 0);

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Select first two rows
            await favoritesPage.selectTableRow(0);
            await favoritesPage.selectTableRow(1);

            // Verify selection count
            const selectedCount = await favoritesPage.getSelectedRowCount();
            expect(selectedCount).toBe(2);
        });

        test('should show bulk action buttons when rows selected', async ({
                                                                              page,
                                                                              isolatedUsers,
                                                                              dbManager,
                                                                              mapMode
                                                                          }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 2, 0);

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Initially bulk buttons should not be visible
            const bulkEditButton = page.locator(favoritesPage.selectors.bulkEditButton);
            const reconcileSelectedButton = page.locator(favoritesPage.selectors.reconcileSelectedButton);

            await expect.poll(() => bulkEditButton.isVisible()).toBe(false);
            await expect.poll(() => reconcileSelectedButton.isVisible()).toBe(false);

            // Select a row
            await favoritesPage.selectTableRow(0);

            // Now buttons should be visible
            await expect.poll(() => bulkEditButton.isVisible()).toBe(true);
            await expect.poll(() => reconcileSelectedButton.isVisible()).toBe(true);
        });

        test('should perform bulk edit of city and country', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites with different cities
            const fav1Id = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Favorite 1',
                city: 'Old City 1',
                country: 'Old Country 1',
                latitude: 40.7128,
                longitude: -74.0060
            });

            const fav2Id = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Favorite 2',
                city: 'Old City 2',
                country: 'Old Country 2',
                latitude: 42.3601,
                longitude: -71.0589
            });

            const fav3Id = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Favorite 3',
                city: 'Old City 3',
                country: 'Old Country 3',
                latitude: 34.0522,
                longitude: -118.2437
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Select first two rows (will update fav1 and fav2, leave fav3 unchanged)
            await favoritesPage.selectTableRow(0);
            await favoritesPage.selectTableRow(1);

            // Click bulk edit
            await favoritesPage.clickBulkEdit();
            await favoritesPage.waitForBulkEditDialog();

            // Fill in new city and country
            const dialog = page.locator(favoritesPage.selectors.bulkEditDialog);

            // Enable and fill city field (autocomplete input)
            const cityCheckbox = dialog.locator('label:has-text("City")').locator('..').locator('input[type="checkbox"]');
            await cityCheckbox.check();

            const cityInput = dialog.locator('.p-autocomplete input.p-autocomplete-input[placeholder*="city"]');
            await cityInput.click();
            await cityInput.fill('New York');
            // Close the suggestion list so it cannot cover the next control; the dialog must stay open.
            await TestHelpers.dismissAutocompleteSuggestions(cityInput);
            await expect(dialog).toBeVisible();

            // Enable and fill country field (autocomplete input)
            const countryCheckbox = dialog.locator('label:has-text("Country")').locator('..').locator('input[type="checkbox"]');
            await countryCheckbox.check();

            const countryInput = dialog.locator('.p-autocomplete input.p-autocomplete-input[placeholder*="country"]');
            await countryInput.click();
            await countryInput.fill('USA');
            // Close the suggestion list so it cannot cover the next control; the dialog must stay open.
            await TestHelpers.dismissAutocompleteSuggestions(countryInput);
            await expect(dialog).toBeVisible();

            // Submit bulk edit
            const saved = page.waitForResponse(r => r.request().method() === 'PATCH' && new URL(r.url()).pathname === '/api/v1/favorites/bulk-update');
            const saveButton = dialog.locator('button:has-text("Update")');
            await saveButton.click();

            // Handle possible typo detection dialog
            const continueButton = page.locator('button:has-text("Continue Anyway")');
            await expect(page.locator('button:has-text("Continue Anyway"), .p-toast-message-success').filter({ visible: true }).first()).toBeVisible();
            if (await continueButton.isVisible()) {
                await continueButton.click();
            }

            // Wait for success
            expect((await saved).ok()).toBe(true);

            // Verify database - first two favorites should be updated
            const result1 = await dbManager.client.query(
                'SELECT city, country FROM favorite_locations WHERE id = $1',
                [fav1Id]
            );
            expect(result1.rows[0].city).toBe('New York');
            expect(result1.rows[0].country).toBe('USA');

            const result2 = await dbManager.client.query(
                'SELECT city, country FROM favorite_locations WHERE id = $1',
                [fav2Id]
            );
            expect(result2.rows[0].city).toBe('New York');
            expect(result2.rows[0].country).toBe('USA');

            // Third favorite should remain unchanged
            const result3 = await dbManager.client.query(
                'SELECT city, country FROM favorite_locations WHERE id = $1',
                [fav3Id]
            );
            expect(result3.rows[0].city).toBe('Old City 3');
            expect(result3.rows[0].country).toBe('Old Country 3');

            // Reload and verify in table
            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Verify updated values appear in table
            const tableText = await page.locator('.favorites-table').textContent();
            expect(tableText).toContain('New York');
            expect(tableText).toContain('USA');
        });

        test('should perform bulk edit of only city', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites
            const fav1Id = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Favorite A',
                city: 'Boston',
                country: 'USA',
                latitude: 42.3601,
                longitude: -71.0589
            });

            const fav2Id = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Favorite B',
                city: 'Cambridge',
                country: 'USA',
                latitude: 42.3736,
                longitude: -71.1097
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Select both rows
            await favoritesPage.selectTableRow(0);
            await favoritesPage.selectTableRow(1);

            // Click bulk edit
            await favoritesPage.clickBulkEdit();
            await favoritesPage.waitForBulkEditDialog();

            // Enable and fill only city field (leave country unchecked)
            const dialog = page.locator(favoritesPage.selectors.bulkEditDialog);

            // Enable city field (autocomplete input)
            const cityCheckbox = dialog.locator('label:has-text("City")').locator('..').locator('input[type="checkbox"]');
            await cityCheckbox.check();

            const cityInput = dialog.locator('.p-autocomplete input.p-autocomplete-input[placeholder*="city"]');
            await cityInput.click();
            await cityInput.fill('San Francisco');
            // Close the suggestion list so it cannot cover the next control; the dialog must stay open.
            await TestHelpers.dismissAutocompleteSuggestions(cityInput);
            await expect(dialog).toBeVisible();

            // Do NOT enable country field - leave it unchecked so it won't be updated

            // Submit
            const saved = page.waitForResponse(r => r.request().method() === 'PATCH' && new URL(r.url()).pathname === '/api/v1/favorites/bulk-update');
            const saveButton = dialog.locator('button:has-text("Update")');
            await saveButton.click();

            // Handle possible typo detection dialog
            const continueButton = page.locator('button:has-text("Continue Anyway")');
            await expect(page.locator('button:has-text("Continue Anyway"), .p-toast-message-success').filter({ visible: true }).first()).toBeVisible();
            if (await continueButton.isVisible()) {
                await continueButton.click();
            }

            expect((await saved).ok()).toBe(true);

            // Verify database - city updated, country unchanged
            const result1 = await dbManager.client.query(
                'SELECT city, country FROM favorite_locations WHERE id = $1',
                [fav1Id]
            );
            expect(result1.rows[0].city).toBe('San Francisco');
            expect(result1.rows[0].country).toBe('USA'); // Should remain unchanged

            const result2 = await dbManager.client.query(
                'SELECT city, country FROM favorite_locations WHERE id = $1',
                [fav2Id]
            );
            expect(result2.rows[0].city).toBe('San Francisco');
            expect(result2.rows[0].country).toBe('USA'); // Should remain unchanged
        });
    });

    test.describe('Reconcile Favorites', () => {
        test('should show reconcile all button', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Initially button should be disabled (no favorites)
            await expect.poll(() => favoritesPage.isReconcileAllButtonDisabled()).toBe(true);

            // Create a favorite
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Test',
                city: null,
                country: null,
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Button should now be enabled
            await expect.poll(() => favoritesPage.isReconcileAllButtonDisabled()).toBe(false);
        });

        test('should open reconcile dialog for all favorites', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 2, 0);

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Click reconcile all
            await favoritesPage.clickReconcileAll();

            // Verify reconcile dialog opens
            await favoritesPage.waitForReconcileDialog();

            const dialog = page.locator(favoritesPage.selectors.reconcileDialog);
            await expect.poll(() => dialog.isVisible()).toBe(true);
        });

        test('should open reconcile dialog for selected favorites', async ({
                                                                               page,
                                                                               isolatedUsers,
                                                                               dbManager,
                                                                               mapMode
                                                                           }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 3, 0);

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Select rows
            await favoritesPage.selectTableRow(0);
            await favoritesPage.selectTableRow(1);

            // Click reconcile selected
            await favoritesPage.clickReconcileSelected();

            // Verify reconcile dialog opens
            await favoritesPage.waitForReconcileDialog();

            const dialog = page.locator(favoritesPage.selectors.reconcileDialog);
            await expect.poll(() => dialog.isVisible()).toBe(true);
        });
    });

    test.describe('View Details', () => {
        test('should navigate to place details when clicking view button', async ({
                                                                                      page,
                                                                                      isolatedUsers,
                                                                                      dbManager,
                                                                                      mapMode
                                                                                  }) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite
            const favoriteId = await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'View Test',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Click view details
            await favoritesPage.clickViewDetails(0);

            // Verify navigation to place details page
            await page.waitForURL(`**/app/place-details/favorite/${favoriteId}`, {timeout: 10000});
            expect(page.url()).toContain(`/app/place-details/favorite/${favoriteId}`);
        });
    });

    test.describe('Show on Map', () => {
        test('should focus on map when clicking show on map button', async ({
                                                                                page,
                                                                                isolatedUsers,
                                                                                dbManager,
                                                                                mapMode
                                                                            }) => {
            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create a favorite
            await TestSetupHelper.createFavoritePoint(dbManager, user.id, {
                name: 'Map Focus Test',
                city: 'New York',
                country: 'USA',
                latitude: 40.7128,
                longitude: -74.0060
            });

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Click show on map
            await favoritesPage.clickShowOnMap(0);

            await expect.poll(() => page.evaluate(() => {
                const map = window.__GP_E2E_MAPS['favorites-map'];
                const center = map.getCenter();
                return Math.abs(center.lat - 40.7128) < 0.001 && Math.abs(center.lng + 74.0060) < 0.001;
            })).toBe(true);
        });
    });

    test.describe('Empty State', () => {
        test('should show empty state when no favorites exist', async ({page, isolatedUsers, dbManager, mapMode}) => {
            test.skip(mapMode === 'VECTOR', 'Renderer-independent behavior is covered by chromium.');
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Verify empty state
            await expect.poll(() => favoritesPage.isTableEmpty()).toBe(true);

            // Verify empty message text
            const emptyState = page.locator('.gp-empty-state');
            const text = await emptyState.textContent();
            expect(text).toContain('No Favorite Locations Found');
        });
    });

    test.describe('Context Menu on Pending Favorites', () => {
        test('should show context menu on pending favorite marker', async ({
                                                                               page,
                                                                               isolatedUsers,
                                                                               dbManager,
                                                                               mapMode
                                                                           }) => {
            const {favoritesPage} = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Enable bulk mode and add pending
            await favoritesPage.toggleBulkMode();

            await favoritesPage.addFavoritePointInBulkMode(300, 300, 'Pending Test');

            // Right-click on pending marker
            await favoritesPage.rightClickPendingMarker(0);
            await favoritesPage.waitForMapContextMenu();

            // Verify context menu has "Remove from Pending" option
            const removeItem = page.locator('.p-contextmenu-item-label:has-text("Remove from Pending")');
            await expect.poll(() => removeItem.isVisible()).toBe(true);
        });
    });

    test.describe('Responsive Behavior', () => {
        test('should handle mobile viewport', async ({page, isolatedUsers, dbManager, mapMode}) => {
            // Set mobile viewport
            await page.setViewportSize({width: 375, height: 667});

            const {
                favoritesPage,
                user
            } = await TestSetupHelper.loginAndNavigateToFavoritesPage(page, dbManager, createManagedUser(isolatedUsers), {mapMode});

            // Create favorites
            await TestSetupHelper.createMultipleFavorites(dbManager, user.id, 2, 0);

            await page.reload();
            await favoritesPage.waitForPageLoad();

            // Verify page still works on mobile
            const rowCount = await favoritesPage.getTableRowCount();
            expect(rowCount).toBe(2);

            // Verify map is still visible
            const map = page.locator(favoritesPage.selectors.leafletMap);
            await expect.poll(() => map.isVisible()).toBe(true);
        });
    });
});
