// Copyright 2026 The go-runtime Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.


import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { navigationTarget, parseMetadata, resolvePath } from '../odata/index.ts';
import { filterOf, matches } from './filter.ts';
import { actionLabel, detailView, listView, mergedDetailView, valueHelpFilter } from './view.ts';

const m = parseMetadata(JSON.parse(readFileSync(new URL('../../test/fixtures/company-service.json', import.meta.url), 'utf8')));

describe('list view', () => {
  const v = listView(m, 'Companies');

  it('takes columns, filter fields, sort and actions from Frontend.ListPage', () => {
    expect(v.typeNamePlural).toBe('Companies');
    expect(v.columns.map((c) => c.field.name)).toEqual(['COMPANY_ID', 'NAME', 'TRDEMOOTTO_OTTO_ID', 'CITY', 'COUNTRY', 'STATUS']);
    expect(v.columns[0]).toMatchObject({ width: 8, importance: 'HIGH' });
    expect(v.columns[3]?.width).toBeNull();
    expect(v.filterFields.map((f) => f.name)).toEqual(['NAME', 'COUNTRY', 'STATUS', 'TRDEMOOTTO_OTTO_ID']);
    expect(v.sort).toEqual([{ field: 'NAME', descending: false }]);
    expect(v.actions).toEqual(['TRDEMOFIN.BLOCK', 'TRDEMOFIN.TRDEMOOTTO_SYNC']);
    expect(v.insertable && v.deletable).toBe(true);
  });

  it('reads labels, fixed values, value helps and rules of fields', () => {
    const status = v.columns.find((c) => c.field.name === 'STATUS')?.field;
    expect(status?.computed).toBe(true);
    expect(status?.fixedValues?.[1]).toEqual({ value: 'BLOCKED', label: 'Blocked for postings' });
    const country = v.filterFields.find((f) => f.name === 'COUNTRY');
    expect(country?.valueHelp).toEqual({ set: 'Countries', property: 'COUNTRY_CODE', search: ['COUNTRY_CODE', 'NAME', 'CURRENCY'], conditions: [] });
    if (!country?.valueHelp) throw new Error('no value help');
    expect(valueHelpFilter(country.valueHelp, "Côte d'I")).toBe(
      "contains(tolower(COUNTRY_CODE),'côte d''i') or contains(tolower(NAME),'côte d''i') or contains(tolower(CURRENCY),'côte d''i')",
    );
    expect(country?.label).toBe('Country');
    const id = v.columns[0]?.field;
    expect(id).toMatchObject({ key: true, immutable: true, label: 'Company' });
    expect(v.columns[1]?.field.mandatory).toBe(true);
  });

  it('restricts a value help by the other fields of the foreign key', () => {
    const doc = JSON.parse(readFileSync(new URL('../../test/fixtures/company-service.json', import.meta.url), 'utf8'));
    doc.TRDEMOFIN.$Annotations['TRDEMOFIN.TRDEMOFIN_COMPANIES/COUNTRY']['@RT.ValueList'].Parameters.unshift({
      LocalProperty: { $PropertyPath: 'NAME' },
      ValueListProperty: 'NAME',
    });
    const help = listView(parseMetadata(doc), 'Companies').filterFields.find((f) => f.name === 'COUNTRY')?.valueHelp;
    if (!help) throw new Error('no value help');
    expect(help.conditions).toEqual([{ local: 'NAME', property: 'NAME', type: 'Edm.String' }]);
    expect(valueHelpFilter(help, '', { NAME: null })).toBeUndefined();
    expect(valueHelpFilter(help, '', { NAME: '' })).toBe("NAME eq ''");
    expect(valueHelpFilter(help, 'at', { NAME: "O'Neil" })).toBe(
      "NAME eq 'O''Neil' and (contains(tolower(COUNTRY_CODE),'at') or contains(tolower(NAME),'at') or contains(tolower(CURRENCY),'at'))",
    );
  });

  it('creates with the generic form, an app or not at all', () => {
    const doc = JSON.parse(readFileSync(new URL('../../test/fixtures/company-service.json', import.meta.url), 'utf8'));
    const lp = doc.TRDEMOFIN.$Annotations['TRDEMOFIN.TRDEMOFIN_COMPANIES']['@Frontend.ListPage'];
    expect(v.createApp).toBeNull();
    lp.Create = 'APP';
    lp.CreateApp = '/TRDEMOFINUI/NEW_COMPANY';
    expect(listView(parseMetadata(doc), 'Companies')).toMatchObject({ insertable: true, createApp: '/TRDEMOFINUI/NEW_COMPANY' });
    lp.Create = 'NONE';
    expect(listView(parseMetadata(doc), 'Companies')).toMatchObject({ insertable: false, createApp: null });
  });

  it('shows the key and all fields without annotations', () => {
    const c = listView(m, 'Countries');
    expect(c.columns.map((x) => x.field.name)).toEqual(['COUNTRY_CODE', 'NAME', 'CURRENCY']);
    expect(c.insertable).toBe(false);
  });
});

describe('detail view', () => {
  it('takes header, sections, groups and tables from the annotations', () => {
    const d = detailView(m, 'Companies');
    expect(d).toMatchObject({ typeName: 'Company', titleField: 'NAME', subtitleField: 'COMPANY_ID', descriptionField: 'CITY' });
    expect(d.sections.map((s) => s.id)).toEqual(['GENERAL', '/TRDEMOOTTOUI/MARKETPLACE', 'CONTACTS', '/TRDEMOOTTOUI/CHANNELS']);
    expect(d.sections[0]?.groups[1]?.fields.map((f) => f.name)).toEqual(['STREET', 'POSTAL_CODE', 'CITY', 'COUNTRY']);
    expect(d.sections[2]?.table).toBe('Contacts');
    expect(d.concurrency).toEqual(['CHANGED_AT']);
    expect(d.actions).toEqual(['TRDEMOFIN.BLOCK']);
  });

  it('leaves out tables that the type of a merged set lacks', () => {
    const d = detailView(m, 'Companies');
    const countries = m.entitySets.Countries;
    if (!countries) throw new Error('no Countries');
    expect(mergedDetailView(d, countries).sections.map((s) => s.id)).toEqual(['GENERAL', '/TRDEMOOTTOUI/MARKETPLACE']);
    const companies = m.entitySets.Companies;
    if (!companies) throw new Error('no Companies');
    expect(mergedDetailView(d, companies).sections.map((s) => s.id)).toEqual(['GENERAL', '/TRDEMOOTTOUI/MARKETPLACE', 'CONTACTS', '/TRDEMOOTTOUI/CHANNELS']);
  });

  it('labels actions', () => {
    expect(actionLabel(m, 'TRDEMOFIN.TRDEMOOTTO_SYNC')).toBe('Gives the company a partner ID at OTTO');
    expect(actionLabel(m, 'TRDEMOFIN.BLOCK')).toBe('BLOCK');
  });
});

describe('contained navigations', () => {
  const companies = m.entitySets.Companies;
  if (!companies) throw new Error('no Companies');

  it('give an entity set of the target type with the restrictions of the parent', () => {
    const set = navigationTarget(m, companies, 'TRDEMOOTTO_COMPANY_CHANNELS');
    expect(set?.name).toBe('TRDEMOOTTO_COMPANY_CHANNELS');
    expect(set?.type.name).toBe('TRDEMOFIN.TRDEMOOTTO_COMPANY_CHANNELS');
    expect(set?.containedIn).toEqual({ set: companies, navigation: 'TRDEMOOTTO_COMPANY_CHANNELS' });
    if (!set) throw new Error('no contained set');
    const lv = listView(m, set);
    expect(lv.columns.map((c) => c.field.heading)).toEqual(['Sales channel']);
    expect(lv).toMatchObject({ typeNamePlural: 'Sales channels', insertable: true, deletable: true });
    const dv = detailView(m, set);
    expect(dv).toMatchObject({ typeName: 'Sales channel', titleField: 'CHANNEL', updatable: true, deletable: true, concurrency: [] });
    expect(dv.sections[0]?.groups[0]?.fields.find((f) => f.name === 'COMPANY_ID')?.computed).toBe(true);
    // Bound navigations keep their entity set.
    expect(navigationTarget(m, companies, 'Contacts')).toBe(m.entitySets.Contacts);
    expect(navigationTarget(m, companies, 'NOPE')).toBeNull();
    // Contained entities of contained entities cannot be addressed.
    expect(navigationTarget(m, set, 'TRDEMOOTTO_COMPANY_CHANNELS')).toBeNull();
  });

  it('follow the restrictions that the parent set states for them', () => {
    const readOnly = {
      ...companies,
      annotations: {
        ...companies.annotations,
        'Capabilities.NavigationRestrictions': {
          RestrictedProperties: [
            {
              NavigationProperty: { $NavigationPropertyPath: 'TRDEMOOTTO_COMPANY_CHANNELS' },
              InsertRestrictions: { Insertable: false },
              UpdateRestrictions: { Updatable: false },
              DeleteRestrictions: { Deletable: false },
            },
          ],
        },
      },
    };
    const set = navigationTarget(m, readOnly, 'TRDEMOOTTO_COMPANY_CHANNELS');
    if (!set) throw new Error('no contained set');
    expect(listView(m, set)).toMatchObject({ insertable: false, deletable: false });
    expect(detailView(m, set)).toMatchObject({ updatable: false, deletable: false });
  });

  it('are resolved from paths below their parent', () => {
    expect(resolvePath(m, "Companies('C1')/TRDEMOOTTO_COMPANY_CHANNELS(CHANNEL_ID=1)")).toMatchObject({
      set: { name: 'TRDEMOOTTO_COMPANY_CHANNELS' },
      parent: "Companies('C1')",
    });
    expect(resolvePath(m, "Companies('C/1')/TRDEMOOTTO_COMPANY_CHANNELS")?.parent).toBe("Companies('C/1')");
    expect(resolvePath(m, "Companies('C1')/Contacts")?.set).toBe(m.entitySets.Contacts);
    expect(resolvePath(m, "Companies('C1')")).toEqual({ set: companies, parent: null });
    expect(resolvePath(m, 'Companies')?.set).toBe(companies);
    expect(resolvePath(m, 'Companies/TRDEMOOTTO_COMPANY_CHANNELS')).toBeNull();
    expect(resolvePath(m, "Nope('1')")).toBeNull();
    expect(resolvePath(m, "Companies('C1')/TRDEMOOTTO_COMPANY_CHANNELS(1)/X")).toBeNull();
  });
});

describe('filter', () => {
  const v = listView(m, 'Companies');

  it('matches text in part and fixed values and value helps exactly', () => {
    expect(filterOf(v.filterFields, { NAME: "O'B", COUNTRY: 'DE', STATUS: null, TRDEMOOTTO_OTTO_ID: '' })).toBe("contains(NAME,'O''B') and COUNTRY eq 'DE'");
    expect(filterOf(v.filterFields, {})).toBeUndefined();
  });

  it('filters rows in the browser the same way', () => {
    expect(matches(v.filterFields, { NAME: 'acme', STATUS: 'ACTIVE' }, { NAME: 'ACME Ltd', STATUS: 'ACTIVE' })).toBe(true);
    expect(matches(v.filterFields, { NAME: 'acme', STATUS: 'ACTIVE' }, { NAME: 'ACME Ltd', STATUS: 'CLOSED' })).toBe(false);
  });
});
